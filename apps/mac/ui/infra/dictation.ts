import { cleanup, computed, signal, untracked, type JSX } from "nsh";

import type { HostAsrPhase, HostAsrState } from "@vibevalley/protocol";

import { api, background, reasonOf } from "./api";
import { useInterval } from "./base/timer";

const idle: HostAsrState = { phase: "idle", micLevel: 0, text: "", partial: "", problem: null };

/** Minutes and seconds since dictation started, as the recording timer shows it. */
export function formatDictateElapsed(ms: number): string {
  const sec = Math.max(0, Math.floor(ms / 1000));
  const m = Math.floor(sec / 60);
  const s = sec % 60;
  return `${m}:${String(s).padStart(2, "0")}`;
}

/** What has been heard so far: the settled words, then the words still being recognized. */
export function joinDictated(committed: string, partial: string): string {
  const c = committed.trim();
  const p = partial.trim();
  if (!c) return p;
  if (!p) return c;
  const needSpace = /[A-Za-z0-9]$/u.test(c) && /^[A-Za-z0-9]/u.test(p);
  return needSpace ? `${c} ${p}` : `${c}${p}`;
}

/** The text with the dictated words put between `before` and `after`, and the caret right after them. */
export function spliceDictated(before: string, dictated: string, after: string): { next: string; caret: number } {
  if (!dictated) {
    return { next: `${before}${after}`, caret: before.length };
  }
  const needLead = before.length > 0 && !/\s$/u.test(before) && /^[A-Za-z0-9]/u.test(dictated);
  const lead = needLead ? " " : "";
  const prefix = `${before}${lead}${dictated}`;
  return { next: `${prefix}${after}`, caret: prefix.length };
}

export interface DictationTarget {
  /** The box's text now. */
  getText: () => string;
  /** The selection the dictated words replace (a caret when start equals end). */
  getSelection: () => { start: number; end: number };
  /** Puts the box's text and caret; dictation calls it as words arrive. */
  apply: (text: string, caret: number) => void;
  /** A problem to show; `refused` is true when dictation could not start at all. */
  onProblem: (message: string, refused: boolean) => void;
}

export interface Dictation {
  readonly phase: () => HostAsrPhase;
  readonly active: () => boolean;
  /** Microphone level, 0 to 1. */
  readonly level: () => number;
  /** Time spent listening, as `m:ss`. */
  readonly elapsed: () => string;
  /** The unpolished transcript, offered after polishing changed it; undefined when there is nothing to go back to. */
  readonly raw: () => { raw: string; caret: number } | undefined;
  /** True while dictation itself is writing to the box, so the box's change handler can tell it from typing. */
  readonly applying: () => boolean;
  /** Starts dictating at the selection, or stops when already dictating. */
  readonly toggle: () => Promise<void>;
  /** Stops dictating; `discard` drops what it would still write (the box was sent or cleared). */
  readonly stop: (discard?: boolean) => Promise<void>;
  /** Puts back the unpolished transcript. */
  readonly revert: () => void;
  /** The user changed the box: the offer to put back the unpolished transcript no longer fits. */
  readonly edited: () => void;
}

/** Dictation into one text box through the host's speech recognition; polls it while active and stops when the owner ends. */
export function createDictation(target: DictationTarget): Dictation {
  const asr = signal<HostAsrState>(idle);
  const anchor = signal<{ before: string; after: string } | undefined>(undefined);
  const since = signal<number | undefined>(undefined);
  const now = signal(Date.now());
  const rawRevert = signal<{ raw: string; caret: number } | undefined>(undefined);
  const id = crypto.randomUUID();
  let polling = false;
  let starting = false;
  let closed = false;
  let applying = false;

  const write = (next: string, caret: number) => {
    applying = true;
    try {
      target.apply(next, caret);
    } finally {
      applying = false;
    }
  };

  const take = (next: HostAsrState) => {
    asr.set(next);
    if (next.phase === "listening") {
      if (since() === undefined) {
        const at = Date.now();
        since.set(at);
        now.set(at);
      }
    } else if (next.phase === "idle") {
      since.set(undefined);
    }
    if (next.problem) target.onProblem(next.problem, false);
    const at = anchor();
    const live = joinDictated(next.text, next.partial);
    if (at && live) {
      const merged = spliceDictated(at.before, live, at.after);
      write(merged.next, merged.caret);
    }
    if (next.phase === "idle") {
      if (at && next.rawText !== undefined && next.rawText.trim() !== "" && next.rawText.trim() !== next.text.trim()) {
        const rawMerged = spliceDictated(at.before, next.rawText, at.after);
        rawRevert.set({ raw: rawMerged.next, caret: rawMerged.caret });
      } else {
        rawRevert.set(undefined);
      }
      anchor.set(undefined);
    }
  };

  const ops = { start: api.host.asrStart, stop: api.host.asrStop, state: api.host.asrState } as const;
  const call = async (op: keyof typeof ops) => {
    const state = await ops[op]({ id });
    if (closed && op === "start") {
      background(api.host.asrStop({ id }));
      return;
    }
    if (!closed) take(state);
  };

  const stop = async (discard = false) => {
    if (discard) {
      anchor.set(undefined);
      since.set(undefined);
      rawRevert.set(undefined);
    }
    try {
      await call("stop");
    } catch (error) {
      anchor.set(undefined);
      since.set(undefined);
      asr.set(idle);
      target.onProblem(reasonOf(error), false);
    }
  };

  const toggle = async () => {
    if (starting) return;
    if (asr().phase !== "idle") {
      await stop(false);
      return;
    }
    starting = true;
    rawRevert.set(undefined);
    const { start, end } = untracked(target.getSelection);
    const current = untracked(target.getText);
    const safeStart = Math.max(0, Math.min(start, current.length));
    const safeEnd = Math.max(safeStart, Math.min(end, current.length));
    anchor.set({ before: current.slice(0, safeStart), after: current.slice(safeEnd) });
    try {
      await call("start");
    } catch (error) {
      anchor.set(undefined);
      since.set(undefined);
      target.onProblem(reasonOf(error), true);
    } finally {
      starting = false;
    }
  };

  // Only a running dictation polls: an idle composer keeps no timer.
  const running = computed(() => asr().phase !== "idle");
  useInterval(
    () => {
      if (since() !== undefined) now.set(Date.now());
      if (polling || asr().phase === "idle") return;
      polling = true;
      void call("state")
        .catch((error: unknown) => {
          anchor.set(undefined);
          since.set(undefined);
          asr.set(idle);
          target.onProblem(reasonOf(error), false);
        })
        .finally(() => {
          polling = false;
        });
    },
    80,
    running,
  );

  cleanup(() => {
    closed = true;
    if (asr().phase !== "idle") background(api.host.asrStop({ id }));
  });

  return {
    phase: () => asr().phase,
    active: () => asr().phase !== "idle",
    level: () => asr().micLevel,
    elapsed: () => {
      const started = since();
      return started === undefined ? "0:00" : formatDictateElapsed(now() - started);
    },
    raw: () => rawRevert(),
    applying: () => applying,
    toggle,
    stop,
    revert: () => {
      const r = untracked(rawRevert);
      if (!r) return;
      write(r.raw, r.caret);
      rawRevert.set(undefined);
    },
    edited: () => {
      if (!applying) rawRevert.set(undefined);
    },
  };
}

/**
 * A mic control bound to a text box, built in `features/voice` and handed to views that may not import features (the
 * workspace shell) by whoever mounts them (`ShellApp`).
 */
export type DictateSlot = (
  text: () => string,
  set: (next: string) => void,
  testid: string,
) => { readonly control: () => JSX.Element; readonly select: (range: { readonly start: number; readonly end: number }) => void };

import { effect, keymap, untracked } from "nsh";

export type ReadlineAction =
  | "lineStart"
  | "lineEnd"
  | "charBack"
  | "charForward"
  | "lineUp"
  | "lineDown"
  | "killToLineEnd"
  | "killToLineStart"
  | "killWordBack"
  | "deleteBack"
  | "deleteForward";

export interface TextSelection {
  readonly start: number;
  readonly end: number;
}

export interface ReadlineEditResult {
  readonly text: string;
  readonly caret: number;
  readonly changed: boolean;
}

function clampOffset(text: string, pos: number): number {
  if (!Number.isFinite(pos) || pos <= 0) return 0;
  return Math.min(text.length, Math.trunc(pos));
}

function isLowSurrogate(code: number): boolean {
  return code >= 0xdc00 && code <= 0xdfff;
}

function isHighSurrogate(code: number): boolean {
  return code >= 0xd800 && code <= 0xdbff;
}

function prevCodePoint(text: string, pos: number): number {
  if (pos <= 0) return 0;
  const p = pos - 1;
  if (p > 0 && isLowSurrogate(text.charCodeAt(p)) && isHighSurrogate(text.charCodeAt(p - 1))) {
    return p - 1;
  }
  return p;
}

function nextCodePoint(text: string, pos: number): number {
  if (pos >= text.length) return text.length;
  if (pos + 1 < text.length && isHighSurrogate(text.charCodeAt(pos)) && isLowSurrogate(text.charCodeAt(pos + 1))) {
    return pos + 2;
  }
  return pos + 1;
}

function lineStartOf(text: string, pos: number): number {
  if (pos <= 0) return 0;
  const prevNl = text.lastIndexOf("\n", pos - 1);
  return prevNl === -1 ? 0 : prevNl + 1;
}

function lineEndOf(text: string, pos: number): number {
  const nextNl = text.indexOf("\n", pos);
  return nextNl === -1 ? text.length : nextNl;
}

function isWordChar(ch: string): boolean {
  return /[\p{L}\p{N}_]/u.test(ch);
}

function isHorizontalSpace(ch: string): boolean {
  return ch === " " || ch === "\t";
}

function wordStartBefore(text: string, pos: number): number {
  let i = pos;
  if (i <= 0) return 0;
  // If right after a newline, delete just the newline (matching macOS/readline).
  if (text.charCodeAt(i - 1) === 10) return i - 1;
  while (i > 0) {
    const prev = prevCodePoint(text, i);
    const ch = text.slice(prev, i);
    if (!isHorizontalSpace(ch)) break;
    i = prev;
  }
  if (i === 0) return 0;
  const prev = prevCodePoint(text, i);
  if (text.charCodeAt(prev) === 10) return i;
  const targetIsWord = isWordChar(text.slice(prev, i));
  i = prev;
  while (i > 0) {
    const next = prevCodePoint(text, i);
    const ch = text.slice(next, i);
    if (ch === "\n" || isHorizontalSpace(ch) || isWordChar(ch) !== targetIsWord) break;
    i = next;
  }
  return i;
}

/** Pure Cocoa / Emacs / Readline text-editing transition over UTF-16 selection indices. */
export function applyReadline(text: string, sel: TextSelection, action: ReadlineAction): ReadlineEditResult {
  const a = clampOffset(text, sel.start);
  const b = clampOffset(text, sel.end);
  const lo = Math.min(a, b);
  const hi = Math.max(a, b);
  const hasSelection = lo !== hi;

  switch (action) {
    case "lineStart": {
      const caret = lineStartOf(text, lo);
      return { text, caret, changed: false };
    }
    case "lineEnd": {
      const caret = lineEndOf(text, hi);
      return { text, caret, changed: false };
    }
    case "charBack": {
      const caret = hasSelection ? lo : prevCodePoint(text, lo);
      return { text, caret, changed: false };
    }
    case "charForward": {
      const caret = hasSelection ? hi : nextCodePoint(text, hi);
      return { text, caret, changed: false };
    }
    case "lineUp": {
      const curLineStart = lineStartOf(text, lo);
      if (curLineStart === 0) return { text, caret: 0, changed: false };
      const col = lo - curLineStart;
      const prevLineEnd = curLineStart - 1;
      const prevLineStart = lineStartOf(text, prevLineEnd);
      const caret = Math.min(prevLineStart + col, prevLineEnd);
      return { text, caret, changed: false };
    }
    case "lineDown": {
      const curLineStart = lineStartOf(text, hi);
      const curLineEnd = lineEndOf(text, hi);
      if (curLineEnd >= text.length) return { text, caret: text.length, changed: false };
      const col = hi - curLineStart;
      const nextLineStart = curLineEnd + 1;
      const nextLineEnd = lineEndOf(text, nextLineStart);
      const caret = Math.min(nextLineStart + col, nextLineEnd);
      return { text, caret, changed: false };
    }
    case "killToLineEnd": {
      if (hasSelection) {
        return { text: text.slice(0, lo) + text.slice(hi), caret: lo, changed: true };
      }
      if (lo >= text.length) return { text, caret: lo, changed: false };
      const end = lineEndOf(text, lo);
      const cutEnd = end === lo ? Math.min(text.length, lo + 1) : end;
      return { text: text.slice(0, lo) + text.slice(cutEnd), caret: lo, changed: cutEnd > lo };
    }
    case "killToLineStart": {
      if (hasSelection) {
        return { text: text.slice(0, lo) + text.slice(hi), caret: lo, changed: true };
      }
      if (lo === 0) return { text, caret: 0, changed: false };
      const start = lineStartOf(text, lo);
      const cutStart = start === lo ? lo - 1 : start;
      return { text: text.slice(0, cutStart) + text.slice(lo), caret: cutStart, changed: cutStart < lo };
    }
    case "killWordBack": {
      if (hasSelection) {
        return { text: text.slice(0, lo) + text.slice(hi), caret: lo, changed: true };
      }
      const cutStart = wordStartBefore(text, lo);
      if (cutStart === lo) return { text, caret: lo, changed: false };
      return { text: text.slice(0, cutStart) + text.slice(lo), caret: cutStart, changed: true };
    }
    case "deleteBack": {
      if (hasSelection) {
        return { text: text.slice(0, lo) + text.slice(hi), caret: lo, changed: true };
      }
      const cutStart = prevCodePoint(text, lo);
      if (cutStart === lo) return { text, caret: lo, changed: false };
      return { text: text.slice(0, cutStart) + text.slice(lo), caret: cutStart, changed: true };
    }
    case "deleteForward": {
      if (hasSelection) {
        return { text: text.slice(0, lo) + text.slice(hi), caret: lo, changed: true };
      }
      const cutEnd = nextCodePoint(text, lo);
      if (cutEnd === lo) return { text, caret: lo, changed: false };
      return { text: text.slice(0, lo) + text.slice(cutEnd), caret: lo, changed: true };
    }
  }
}

/** Computes the caret offset after a single text edit (insert/delete) by prefix/suffix diff. */
export function inferCaretAfterEdit(prev: string, next: string): number {
  const minLen = Math.min(prev.length, next.length);
  let prefix = 0;
  while (prefix < minLen && prev.charCodeAt(prefix) === next.charCodeAt(prefix)) prefix++;
  let suffix = 0;
  while (suffix < minLen - prefix && prev.charCodeAt(prev.length - 1 - suffix) === next.charCodeAt(next.length - 1 - suffix)) suffix++;
  return next.length - suffix;
}

/** Binds macOS Cocoa / Emacs readline keys (`Ctrl+A/E/B/F/P/N/K/U/W/H/D`) onto a focused multiline composer. */
export function bindReadlineKeys(opts: {
  readonly enabled: () => boolean;
  readonly getText: () => string;
  readonly getSelection: () => TextSelection;
  readonly setTextAndCaret: (nextText: string, caret: number) => void;
  readonly setCaret: (caret: number) => void;
  readonly onEmptyUp?: (() => void) | undefined;
}): void {
  const run = (action: ReadlineAction) => {
    const text = untracked(opts.getText);
    if (action === "lineUp" && text.length === 0 && opts.onEmptyUp !== undefined) {
      opts.onEmptyUp();
      return;
    }
    const sel = untracked(opts.getSelection);
    const res = applyReadline(text, sel, action);
    if (res.changed) opts.setTextAndCaret(res.text, res.caret);
    else opts.setCaret(res.caret);
  };

  effect(() => {
    if (!opts.enabled()) return;
    return keymap.bind(
      {
        "ctrl+a": () => run("lineStart"),
        "ctrl+e": () => run("lineEnd"),
        "ctrl+b": () => run("charBack"),
        "ctrl+f": () => run("charForward"),
        "ctrl+p": () => run("lineUp"),
        "ctrl+n": () => run("lineDown"),
        "ctrl+k": () => run("killToLineEnd"),
        "ctrl+u": () => run("killToLineStart"),
        "ctrl+w": () => run("killWordBack"),
        "ctrl+h": () => run("deleteBack"),
        "ctrl+d": () => run("deleteForward"),
      },
      { when: "always", overFocused: true },
    );
  });
}

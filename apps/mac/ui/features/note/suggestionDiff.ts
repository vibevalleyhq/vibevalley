/** Splits a before/after pair into a shared prefix, the changed middles and a shared suffix (by code point). */
export function splitSuggestionDiff(before: string, after: string): { pre: string; del: string; ins: string; suf: string } {
  const a = Array.from(before);
  const b = Array.from(after);
  let p = 0;
  while (p < a.length && p < b.length && a[p] === b[p]) p++;
  let s = 0;
  while (s < a.length - p && s < b.length - p && a[a.length - 1 - s] === b[b.length - 1 - s]) s++;
  return {
    pre: a.slice(0, p).join(""),
    del: a.slice(p, a.length - s).join(""),
    ins: b.slice(p, b.length - s).join(""),
    suf: a.slice(a.length - s).join(""),
  };
}

/** One side of a suggestion diff: unchanged context around the changed span. */
export interface SuggestionDiffLine {
  readonly pre: string;
  readonly changed: string;
  readonly suf: string;
}

/**
 * The rows a suggestion card shows, read top to bottom as before → after:
 * `removed` is the current text with the span that goes away (red), `added` is the suggested text with the span that comes in (green).
 * A whole-block delete removes everything and adds nothing.
 */
export function suggestionDiffLines(before: string, after: string, isDelete: boolean): { removed?: SuggestionDiffLine; added?: SuggestionDiffLine } {
  if (isDelete) return before === "" ? {} : { removed: { pre: "", changed: before, suf: "" } };
  const d = splitSuggestionDiff(before, after);
  return {
    ...(before !== "" ? { removed: { pre: d.pre, changed: d.del, suf: d.suf } } : {}),
    ...(after !== "" ? { added: { pre: d.pre, changed: d.ins, suf: d.suf } } : {}),
  };
}

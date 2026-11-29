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

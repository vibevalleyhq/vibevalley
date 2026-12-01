import type { TextStyle } from "nsh";

/** Shows only under a single-line clamp; on a wrapped line there is nothing to cut. */
export const middleEllipsis: TextStyle = { textOverflow: "ellipsis-middle" };

/** A local path as the user reads it: the home folder as `~`. Show the full path on hover and copy the full path. */
export const homeRelativePath = (path: string): string =>
  path.replace(/^\/(?:Users|home)\/[^/]+(?=\/|$)/u, "~").replace(/^[A-Za-z]:\\Users\\[^\\]+(?=\\|$)/u, "~");

/** Rough `text-2xs` (11px) advance width; only decides whether a label fits inside a bar. */
export function estimateLabelWidth(text: string): number {
  let w = 0;
  for (const ch of text) {
    const code = ch.codePointAt(0) ?? 0;
    w += code >= 0x2e80 ? 11 : 6.6;
  }
  return Math.ceil(w);
}

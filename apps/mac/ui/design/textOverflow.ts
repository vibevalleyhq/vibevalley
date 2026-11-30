import type { TextStyle } from "nsh";

/** Shows only under a single-line clamp; on a wrapped line there is nothing to cut. */
export const middleEllipsis: TextStyle = { textOverflow: "ellipsis-middle" };

/** A local path as the user reads it: the home folder as `~`. Show the full path on hover and copy the full path. */
export const homeRelativePath = (path: string): string =>
  path.replace(/^\/(?:Users|home)\/[^/]+(?=\/|$)/u, "~").replace(/^[A-Za-z]:\\Users\\[^\\]+(?=\\|$)/u, "~");

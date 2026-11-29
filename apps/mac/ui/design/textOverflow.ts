import type { TextStyle } from "nsh";

/** Shows only under a single-line clamp; on a wrapped line there is nothing to cut. */
export const middleEllipsis: TextStyle = { textOverflow: "ellipsis-middle" };

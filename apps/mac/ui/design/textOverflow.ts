import type { TextStyle } from "nsh";

/**
 * Cut a one-line path in its middle so both its root and its file name stay readable.
 * nsh has no Tailwind utility for `text-overflow: ellipsis-middle`; pair with `line-clamp-1`.
 */
export const middleEllipsis: TextStyle = { textOverflow: "ellipsis-middle" };

import { effect } from "nsh";

import { setMarkdownIssueRevision } from "../../../design/Markdown";
import { useBoardSlice } from "../../../infra/frame";
import { coreBridge } from "../../../infra/rich";

/** Hands the board's issues to Rust (`VvCore.setIssueDirectory`) so `#12` in messages draws as a chip with its status
 * dot and short title; the returned revision redraws every Markdown's chips. */
export function useIssueChipDirectory(): void {
  const board = useBoardSlice();
  effect(() => {
    const revision = coreBridge()?.setIssueDirectory?.(board()?.issues ?? []);
    if (revision !== undefined) setMarkdownIssueRevision(revision);
  });
}

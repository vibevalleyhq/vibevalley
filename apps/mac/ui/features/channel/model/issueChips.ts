import { effect, host } from "nsh";

import { setMarkdownIssueRevision } from "../../../design/Markdown";
import { useBoardSlice } from "../../../infra/frame";
import { coreBridge } from "../../../infra/rich";

/** Keeps Markdown `#12` chips in sync with Rust's issue directory.
 * In the desktop host, Rust `StateFeed` updates `vibevalley_rich::issue_chip` directly (zero FFI array roundtrip);
 * JS only reads the lightweight revision integer on board seq changes. Offline tests/stories still seed via `setIssueDirectory`. */
export function useIssueChipDirectory(): void {
  const board = useBoardSlice();
  effect(() => {
    const slice = board();
    const bridge = coreBridge();
    if (!bridge) return;
    const revision = host.available() ? bridge.issueDirectoryRevision?.() : bridge.setIssueDirectory?.(slice?.issues ?? []);
    if (revision !== undefined) setMarkdownIssueRevision(revision);
  });
}

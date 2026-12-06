import type { InboxItem } from "@vibevalley/protocol";

function countsForRailBadge(target: InboxItem["target"]): boolean {
  switch (target.kind) {
    case "issue":
    case "session":
    case "runtime":
      return true;
    case "chat":
      return false;
  }
}

/** How many calls wait on the user at an issue or runtime; a mention is counted with the chat's unread instead. */
export const waitingOnUser = (inbox: readonly InboxItem[]) => inbox.filter((c) => countsForRailBadge(c.target)).length;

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

/** Routes the waiting-on-user KPI/row to the actual waiting target instead of blindly opening /chat. */
export function waitingTargetHref(inbox: readonly InboxItem[]): string {
  const first = inbox.find((c) => countsForRailBadge(c.target));
  if (!first) return "/issues";
  switch (first.target.kind) {
    case "issue":
      return `/issues/${encodeURIComponent(first.target.id)}`;
    case "session":
      return `/dashboard/runs?session=${encodeURIComponent(first.target.id)}`;
    case "runtime":
      return "/runtimes";
    case "chat":
      return "/chat";
  }
}

import { effect, signal, untracked } from "nsh";

import { t } from "@vibevalley/i18n";
import { type AppliedIssue, isApiErrorRetryable, type IssueStatus, reasonOfError, VibeValleyApiError } from "@vibevalley/protocol";
import { bySeq, createIntentRunner, type Intent, type IntentFault, type IntentLink, type Intents, normalizeIntentKind } from "@vibevalley/protocol/ui";

import type { RemoteSession } from "./session";

function mobileFaultOf(error: unknown): IntentFault {
  if (error instanceof VibeValleyApiError) {
    return {
      ...(error.bizCode !== undefined ? { bizCode: error.bizCode } : {}),
      tag: error.tag ?? "Client",
      reason: error.reason,
      ...(error.error?.next ? { next: error.error.next } : {}),
      ...(error.error?.settings ? { settings: error.error.settings } : {}),
      ...(error.error?.fix ? { fix: error.error.fix } : {}),
      retryable: isApiErrorRetryable(error),
    };
  }
  return { tag: "Client", reason: reasonOfError(error), retryable: false };
}

export interface MobileIssueStatusMove {
  readonly id: string;
  readonly status: IssueStatus;
}

/** Shared intent runner for mobile issue status updates: attaches `requestKey`, queues when offline, and confirms on `board` slice. */
export function createMobileIssueStatusIntents(session: () => RemoteSession): Intents<MobileIssueStatusMove, AppliedIssue> {
  const kept = signal<ReadonlyMap<string, Intent<MobileIssueStatusMove, AppliedIssue>>>(new Map());
  const kind = normalizeIntentKind<MobileIssueStatusMove, AppliedIssue, "board", () => RemoteSession>(
    {
      slice: "board",
      send: (move, key) => untracked(session).api.issue.status.update({ id: move.id, status: move.status, requestKey: key }),
      confirmed: bySeq,
    },
    (getSession) => untracked(() => getSession().board()),
  );

  return createIntentRunner(kind, {
    context: session,
    link: (): IntentLink => (untracked(() => session().connectionState()) === "connected" ? "open" : "lost"),
    subscribeLink: (listener) => {
      let active = true;
      effect(() => {
        if (!active) return;
        const now: IntentLink = session().connectionState() === "connected" ? "open" : "lost";
        listener(now);
      });
      return () => {
        active = false;
      };
    },
    subscribeSlice: (_slice, listener) => {
      let active = true;
      effect(() => {
        if (!active) return;
        session().board();
        listener();
      });
      return () => {
        active = false;
      };
    },
    getKept: () => untracked(kept),
    setKept: (next) => kept.set(next),
    faultOf: mobileFaultOf,
    timedOutMessage: t("web.base.intent.timedOut"),
    offlineMessage: t("web.base.intent.offline"),
  });
}

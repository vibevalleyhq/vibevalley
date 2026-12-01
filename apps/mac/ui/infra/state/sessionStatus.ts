import { t } from "@vibevalley/i18n";
import type { Phase } from "@vibevalley/protocol";

export type RunStatusBadge = "working" | "listening" | "resting" | "done" | "failed" | "interrupted" | "closed" | "unavailable";

export function sessionActivityAt(phase: Phase, lastRunAt: number | undefined, hiredAt: number): number {
  switch (phase._tag) {
    case "working":
      return phase.since;
    case "closed":
      return phase.at;
    case "resting":
    case "done":
    case "failed":
      return lastRunAt ?? hiredAt;
  }
}

export function sessionStatusBadge(phase: Phase, lastOutcome?: string): RunStatusBadge {
  switch (phase._tag) {
    case "working":
      return "working";
    case "failed":
      return "failed";
    case "closed":
      return "closed";
    case "done":
      return lastOutcome === "interrupted" ? "interrupted" : "done";
    case "resting":
      return lastOutcome === "interrupted" ? "interrupted" : "resting";
  }
}

export function sessionStatusLabel(status: RunStatusBadge): string {
  switch (status) {
    case "working":
      return t("web.session.hub.status.working");
    case "listening":
      return t("web.session.hub.status.listening");
    case "resting":
      return t("web.session.hub.status.resting");
    case "done":
      return t("web.session.hub.status.done");
    case "failed":
      return t("web.session.hub.status.failed");
    case "interrupted":
      return t("web.session.hub.status.interrupted");
    case "closed":
      return t("web.session.hub.status.closed");
    case "unavailable":
      return t("web.session.hub.status.unavailable");
  }
}

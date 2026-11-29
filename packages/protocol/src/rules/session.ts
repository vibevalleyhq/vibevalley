import type { Issue, IssueId, Session, SessionView } from "../shapes";
import { executionsOf, latestSessionIdOf } from "./issues";

type AnySession = Pick<Session | SessionView, "controller" | "role" | "profile" | "cwd" | "policy" | "bindings">;

const sessionIssue = <T extends Pick<Issue, "id" | "assignments">>(sessionId: string, issues: readonly T[]): T | undefined =>
  issues.find((i) => latestSessionIdOf(i) === sessionId || executionsOf(i).some((e) => e.session === sessionId));

export const sessionIssueId = (sessionId: string, issues: readonly Pick<Issue, "id" | "assignments">[]): IssueId | undefined =>
  sessionIssue(sessionId, issues)?.id;

export const sessionChannelId = (s: Pick<AnySession, "bindings">) => s.bindings.find((b) => b.kind === "channel")?.id;

export const sessionRepo = (s: Pick<AnySession, "policy">): string | undefined => {
  switch (s.policy.kind) {
    case "directCwd":
      return s.policy.repo;
    case "sandboxDir":
      return undefined;
  }
};

export const sessionProfile = (s: Pick<AnySession, "profile">): string | undefined => s.profile;

export const isOrchestratorSession = (s: Pick<AnySession, "controller" | "role">): boolean => s.controller === "daemon" && s.role === "orchestrator";

export const isFreeUserSession = (s: Pick<AnySession, "controller" | "bindings">): boolean => s.controller === "user" && s.bindings.length === 0;

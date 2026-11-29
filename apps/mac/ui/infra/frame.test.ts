import "./polyfill";
import { effect, signal } from "nsh";
import { describe, expect, test } from "nsh/test";

import type { Channel, Issue, IssueId, SessionId, SessionView, SliceBundle, SliceKind } from "@vibevalley/protocol";

import { state as baseState } from "../fixtures/workbench";
import { createSlices, SlicesContext, useIssue, useSession, useThreadOwner, type Link, type SlicesSource } from "./frame";
import type { SliceMap } from "./transport";

function makeMockSource(initial: SliceBundle) {
  const values: { [K in SliceKind]: SliceMap[K] } = {
    board: initial.board,
    sessions: initial.sessions,
    collab: initial.collab,
    inbox: initial.inbox,
    ops: initial.ops,
    farm: initial.farm,
  };
  const subscribed: SliceKind[] = [];
  const listeners: { readonly [K in SliceKind]: Set<() => void> } = {
    board: new Set(),
    sessions: new Set(),
    collab: new Set(),
    inbox: new Set(),
    ops: new Set(),
    farm: new Set(),
  };
  let link: Link = "open";
  const linkListeners = new Set<() => void>();

  const source: SlicesSource = {
    get: <K extends SliceKind>(kind: K): SliceMap[K] => values[kind],
    subscribe: (kind: SliceKind, listener: () => void) => {
      subscribed.push(kind);
      listeners[kind].add(listener);
      return () => {
        listeners[kind].delete(listener);
      };
    },
    refresh: (kind: SliceKind) => {
      for (const listener of [...listeners[kind]]) listener();
    },
    link: () => link,
    subscribeLink: (listener) => {
      linkListeners.add(listener);
      return () => {
        linkListeners.delete(listener);
      };
    },
  };

  return {
    source,
    subscribed,
    push: <K extends SliceKind>(kind: K, next: SliceMap[K]) => {
      values[kind] = next;
      for (const listener of [...listeners[kind]]) listener();
    },
  };
}

describe("infra/frame fine-grained entity store", () => {
  test("stays lazy until slice access and isolates entity subscribers on unrelated updates", () => {
    const issueA: Issue = { ...baseState.board.issues[0], id: "iss-a" as IssueId, title: "Issue A", assignments: [] };
    const issueB: Issue = { ...baseState.board.issues[0], id: "iss-b" as IssueId, title: "Issue B", assignments: [] };
    const sessA: SessionView = { ...baseState.sessions.sessions[0], id: "sess-a" as SessionId, name: "Session A" };
    const sessB: SessionView = { ...baseState.sessions.sessions[0], id: "sess-b" as SessionId, name: "Session B" };

    const issueAWithExec: Issue = {
      ...issueA,
      assignments: [
        {
          id: "asgn-1",
          issue: issueA.id,
          agent: "worker",
          assignedAt: 1,
          executions: [{ kind: "worker", session: sessA.id, startedAt: 1 }],
        },
      ],
    };

    const mock = makeMockSource({
      ...baseState,
      board: { ...baseState.board, issues: [issueAWithExec, issueB] },
      sessions: { ...baseState.sessions, sessions: [sessA, sessB] },
    });

    const threadForIssueA = { id: "ch-a", type: "thread", subjectKind: "issue", subjectId: issueA.id } as unknown as Channel;
    const threadForSessB = { id: "ch-b", type: "thread", subjectKind: "talk", subjectId: sessB.id } as unknown as Channel;

    let runsIssueA = 0;
    let runsIssueB = 0;
    let runsSessA = 0;
    let runsSessB = 0;
    let runsOwnerA = 0;
    let runsOwnerB = 0;
    let lastTitleA: string | undefined;
    let lastOwnerAName: string | undefined;

    const alive = signal(true);
    effect(() => {
      if (!alive()) return;
      const store = createSlices(mock.source);
      expect(mock.subscribed).toEqual([]);

      SlicesContext.Provider({
        value: store,
        get children() {
          const selIssueA = useIssue(() => issueA.id);
          const selIssueB = useIssue(() => issueB.id);
          const selSessA = useSession(() => sessA.id);
          const selSessB = useSession(() => sessB.id);
          const ownerA = useThreadOwner(() => threadForIssueA);
          const ownerB = useThreadOwner(() => threadForSessB);

          effect(() => {
            runsIssueA++;
            lastTitleA = selIssueA()?.title;
          });
          effect(() => {
            runsIssueB++;
            void selIssueB();
          });
          effect(() => {
            runsSessA++;
            void selSessA();
          });
          effect(() => {
            runsSessB++;
            void selSessB();
          });
          effect(() => {
            runsOwnerA++;
            lastOwnerAName = ownerA()?.name;
          });
          effect(() => {
            runsOwnerB++;
            void ownerB();
          });
          return null;
        },
      });
    });

    expect(runsIssueA).toBe(1);
    expect(runsIssueB).toBe(1);
    expect(runsSessA).toBe(1);
    expect(runsSessB).toBe(1);
    expect(runsOwnerA).toBe(1);
    expect(runsOwnerB).toBe(1);
    expect(lastOwnerAName).toBe("Session A");

    // Push a fresh board snapshot where ONLY issueA's title changed (issueB is cloned with identical fields).
    mock.push("board", {
      ...baseState.board,
      seq: baseState.board.seq + 1,
      issues: [{ ...issueAWithExec, title: "Issue A v2" }, { ...issueB }],
    });
    expect(lastTitleA).toBe("Issue A v2");
    expect(runsIssueA).toBe(2);
    expect(runsIssueB).toBe(1);
    expect(runsOwnerA).toBe(1);
    expect(runsOwnerB).toBe(1);

    // Push a fresh sessions snapshot where ONLY sessA changed (sessB is cloned with identical fields).
    mock.push("sessions", {
      ...baseState.sessions,
      seq: baseState.sessions.seq + 1,
      sessions: [{ ...sessA, name: "Session A v2" }, { ...sessB }],
    });
    expect(lastOwnerAName).toBe("Session A v2");
    expect(runsSessA).toBe(2);
    expect(runsSessB).toBe(1);
    expect(runsOwnerA).toBe(2);
    expect(runsOwnerB).toBe(1);

    alive.set(false);
  });
});

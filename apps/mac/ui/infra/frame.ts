import { cleanup, computed, signal, untracked, type Accessor, type Signal } from "nsh";

import {
  DEFAULT_ORCHESTRATOR,
  type BoardSlice,
  type Channel,
  type CollabSlice,
  type FarmFrame,
  type HostFrameTypes,
  type InboxSlice,
  type Issue,
  type LiveEvent,
  type OpsSlice,
  type SessionsSlice,
  type SessionView,
  type SliceKind,
} from "@vibevalley/protocol";
import { createSliceStore, type LinkState } from "@vibevalley/protocol/store";

import { isAlwaysActive, useActive } from "./base/activity";
import { frame } from "./bridge";
import { createContext, useContext } from "./solid";
import { onTransportChange, transport, type SliceMap } from "./transport";

export type Link = LinkState;

export interface Slices {
  readonly slice: <K extends SliceKind>(kind: K) => Accessor<SliceMap[K] | undefined>;
  readonly refresh: (kind: SliceKind) => void;
  readonly link: Accessor<Link>;
  readonly sessionsById: Accessor<ReadonlyMap<string, SessionView>>;
  readonly sessionsByIssue: Accessor<ReadonlyMap<string, SessionView>>;
  readonly issuesById: Accessor<ReadonlyMap<string, Issue>>;
}

export interface SlicesSource {
  readonly get: <K extends SliceKind>(kind: K) => SliceMap[K] | undefined;
  readonly subscribe: (kind: SliceKind, listener: () => void) => () => void;
  readonly refresh: (kind: SliceKind) => void;
  readonly link: () => Link;
  readonly subscribeLink: (listener: () => void) => () => void;
}

const sliceStore = createSliceStore(() => transport());

onTransportChange(() => {
  sliceStore.reconnectAll();
});

export const slices: SlicesSource = {
  get: sliceStore.get,
  subscribe: sliceStore.subscribe,
  refresh: sliceStore.refresh,
  link: sliceStore.link,
  subscribeLink: sliceStore.subscribeLink,
};

export const SlicesContext = createContext<Slices>();

const emptySessions = new Map<string, SessionView>();
const emptyIssues = new Map<string, Issue>();

/** Fast structural equality for protocol records (treats missing keys and `undefined` identically). */
function deepEqual(a: unknown, b: unknown): boolean {
  if (Object.is(a, b)) return true;
  if (typeof a !== "object" || typeof b !== "object" || a === null || b === null) return false;
  if (Array.isArray(a)) {
    if (!Array.isArray(b) || a.length !== b.length) return false;
    for (let i = 0; i < a.length; i++) {
      if (!deepEqual(a[i], b[i])) return false;
    }
    return true;
  }
  if (Array.isArray(b)) return false;
  const keysA = Object.keys(a);
  const keysB = Object.keys(b);
  let countA = 0;
  for (let i = 0; i < keysA.length; i++) {
    const key = keysA[i];
    const va: unknown = Reflect.get(a, key);
    if (va === undefined) continue;
    countA++;
    if (!deepEqual(va, Reflect.get(b, key))) return false;
  }
  let countB = 0;
  for (let i = 0; i < keysB.length; i++) {
    if (Reflect.get(b, keysB[i]) !== undefined) countB++;
  }
  return countA === countB;
}

function mapsSameValues<V>(a: ReadonlyMap<string, V>, b: ReadonlyMap<string, V>): boolean {
  if (a === b) return true;
  if (a.size !== b.size) return false;
  for (const [k, v] of a) {
    if (!b.has(k) || !Object.is(b.get(k), v)) return false;
  }
  return true;
}

interface SliceSlot<T> {
  readonly sig: Signal<T | undefined>;
  subscribed: boolean;
  readonly read: Accessor<T | undefined>;
  readonly ensure: () => Accessor<T | undefined>;
}

/** Per-slice reactive signals backed by `source`; each slice subscribes lazily on first use. */
export function createSlices(source: SlicesSource = slices): Slices {
  const disposers: (() => void)[] = [];

  const linkSig = signal<Link>(source.link());
  disposers.push(source.subscribeLink(() => linkSig.set(source.link())));

  cleanup(() => {
    for (const off of disposers) off();
    disposers.length = 0;
  });

  function makeSlot<K extends SliceKind>(kind: K): SliceSlot<SliceMap[K]> {
    const sig = signal<SliceMap[K] | undefined>(undefined, { equals: false });
    const read: Accessor<SliceMap[K] | undefined> = () => sig();
    const slot: SliceSlot<SliceMap[K]> = {
      sig,
      subscribed: false,
      read,
      ensure: () => {
        if (!slot.subscribed) {
          slot.subscribed = true;
          untracked(() => {
            const initial = source.get(kind);
            if (initial !== undefined) sig.set(initial);
            disposers.push(source.subscribe(kind, () => sig.set(source.get(kind))));
          });
        }
        return read;
      },
    };
    return slot;
  }

  const slots: { readonly [K in SliceKind]: SliceSlot<SliceMap[K]> } = {
    board: makeSlot("board"),
    sessions: makeSlot("sessions"),
    collab: makeSlot("collab"),
    inbox: makeSlot("inbox"),
    ops: makeSlot("ops"),
    farm: makeSlot("farm"),
  };

  function ensureSlice<K extends SliceKind>(kind: K): Accessor<SliceMap[K] | undefined> {
    return slots[kind].ensure();
  }

  let prevIssues: ReadonlyMap<string, Issue> = emptyIssues;
  const issuesByIdMemo = computed<ReadonlyMap<string, Issue>>(() => {
    const list = slots.board.sig()?.issues;
    if (!list || list.length === 0) {
      prevIssues = emptyIssues;
      return emptyIssues;
    }
    let changed = list.length !== prevIssues.size;
    const next = new Map<string, Issue>();
    for (let i = 0; i < list.length; i++) {
      const item = list[i];
      const prev = prevIssues.get(item.id);
      if (prev !== undefined && deepEqual(prev, item)) {
        next.set(item.id, prev);
      } else {
        changed = true;
        next.set(item.id, item);
      }
    }
    if (!changed) return prevIssues;
    prevIssues = next;
    return next;
  });

  let prevSessions: ReadonlyMap<string, SessionView> = emptySessions;
  const sessionsByIdMemo = computed<ReadonlyMap<string, SessionView>>(() => {
    const list = slots.sessions.sig()?.sessions;
    if (!list || list.length === 0) {
      prevSessions = emptySessions;
      return emptySessions;
    }
    let changed = list.length !== prevSessions.size;
    const next = new Map<string, SessionView>();
    for (let i = 0; i < list.length; i++) {
      const item = list[i];
      const prev = prevSessions.get(item.id);
      if (prev !== undefined && deepEqual(prev, item)) {
        next.set(item.id, prev);
      } else {
        changed = true;
        next.set(item.id, item);
      }
    }
    if (!changed) return prevSessions;
    prevSessions = next;
    return next;
  });

  let prevSessionsByIssue: ReadonlyMap<string, SessionView> = emptySessions;
  const sessionsByIssueMemo = computed<ReadonlyMap<string, SessionView>>(() => {
    const byId = sessionsByIdMemo();
    // Read deduplicated `issuesByIdMemo()` instead of raw `slots.board.sig()` so unchanged board ticks skip the join.
    const issuesMap = issuesByIdMemo();
    if (byId.size === 0 || issuesMap.size === 0) {
      prevSessionsByIssue = emptySessions;
      return emptySessions;
    }
    // Single O(I) pass over issues/assignments/executions with zero `.flatMap()` allocations.
    const issueIdBySession = new Map<string, string>();
    for (const issue of issuesMap.values()) {
      const assignments = issue.assignments;
      for (let a = 0; a < assignments.length; a++) {
        const executions = assignments[a].executions;
        for (let e = 0; e < executions.length; e++) {
          const sid = executions[e].session;
          if (byId.has(sid) && !issueIdBySession.has(sid)) {
            issueIdBySession.set(sid, issue.id);
          }
        }
      }
    }
    if (issueIdBySession.size === 0) {
      prevSessionsByIssue = emptySessions;
      return emptySessions;
    }
    const next = new Map<string, SessionView>();
    for (const [sid, session] of byId) {
      const issueId = issueIdBySession.get(sid);
      if (issueId !== undefined) next.set(issueId, session);
    }
    if (mapsSameValues(prevSessionsByIssue, next)) return prevSessionsByIssue;
    prevSessionsByIssue = next;
    return next;
  });

  return {
    slice: ensureSlice,
    refresh: (kind: SliceKind): void => {
      ensureSlice(kind);
      source.refresh(kind);
    },
    link: () => linkSig(),
    sessionsById: () => {
      slots.sessions.ensure();
      return sessionsByIdMemo();
    },
    sessionsByIssue: () => {
      slots.sessions.ensure();
      slots.board.ensure();
      return sessionsByIssueMemo();
    },
    issuesById: () => {
      slots.board.ensure();
      return issuesByIdMemo();
    },
  };
}

let shared: Slices | undefined;
const useSlices = (): Slices => {
  const ctx = useContext(SlicesContext);
  if (ctx !== undefined) return ctx;
  if (shared === undefined) {
    const created = createSlices();
    shared = created;
    cleanup(() => {
      if (shared === created) shared = undefined;
    });
  }
  return shared;
};

/**
 * Freezes a reactive slice accessor whenever the enclosing `keepAlive` route is hidden (`!useActive()`),
 * so background routes perform 0 downstream memo/render work on live slice ticks and snap immediately
 * to the newest snapshot upon returning to screen. Zero overhead outside `keepAlive` boundaries.
 */
function gateByActivity<T>(read: Accessor<T>): Accessor<T> {
  const active = useActive();
  if (isAlwaysActive(active)) return read;
  let frozen: { readonly value: T } | undefined;
  return computed(() => {
    if (!active()) {
      frozen ??= { value: untracked(read) };
      return frozen.value;
    }
    const next = read();
    frozen = { value: next };
    return next;
  });
}

function useSlice<K extends SliceKind>(kind: K): Accessor<SliceMap[K] | undefined> {
  return gateByActivity(useSlices().slice(kind));
}

export const useBoardSlice = (): Accessor<BoardSlice | undefined> => useSlice("board");
export const useSessionsSlice = (): Accessor<SessionsSlice | undefined> => useSlice("sessions");
export const useCollabSlice = (): Accessor<CollabSlice | undefined> => useSlice("collab");
export const useInboxSlice = (): Accessor<InboxSlice | undefined> => useSlice("inbox");
export const useOpsSlice = (): Accessor<OpsSlice | undefined> => useSlice("ops");
export const useFarmSlice = (): Accessor<FarmFrame | undefined> => useSlice("farm");
export const useLink = (): Accessor<Link> => useSlices().link;

/** Activity-gated typed host shell frames (`rail`, `files`, `git`, `palette`). */
export const useRailFrame = (): Accessor<HostFrameTypes["rail"] | null> => gateByActivity(frame("rail"));
export const useFilesFrame = (): Accessor<HostFrameTypes["files"] | null> => gateByActivity(frame("files"));
export const useGitFrame = (): Accessor<HostFrameTypes["git"] | null> => gateByActivity(frame("git"));
export const usePaletteFrame = (): Accessor<HostFrameTypes["palette"] | null> => gateByActivity(frame("palette"));

export function useRefreshSlice(kind: SliceKind): () => void {
  const s = useSlices();
  return () => s.refresh(kind);
}

export function useIssuesMap(): Accessor<ReadonlyMap<string, Issue>> {
  return gateByActivity(useSlices().issuesById);
}

export function useSessionsMap(): Accessor<ReadonlyMap<string, SessionView>> {
  return gateByActivity(useSlices().sessionsById);
}

export function useSession(id: Accessor<string | undefined>): Accessor<SessionView | undefined> {
  const byId = useSessionsMap();
  return computed(() => {
    const key = id();
    return key !== undefined ? byId().get(key) : undefined;
  });
}

export function useIssue(id: Accessor<string | undefined>): Accessor<Issue | undefined> {
  const byId = useIssuesMap();
  return computed(() => {
    const key = id();
    return key !== undefined ? byId().get(key) : undefined;
  });
}

export function useThreadOwner(thread: Accessor<Channel>): Accessor<SessionView | undefined> {
  const byId = useSessionsMap();
  const byIssue = gateByActivity(useSlices().sessionsByIssue);
  return computed(() => {
    const c = thread();
    if (c.subjectId === undefined) return undefined;
    if (c.subjectKind === "talk") return byId().get(c.subjectId);
    if (c.subjectKind === "issue") return byIssue().get(c.subjectId);
    return undefined;
  });
}

export type OrchestratorMood = "idle" | "listening" | "thinking" | "speaking" | "unavailable";

const orchestratorSession = (sessions: readonly SessionView[] | undefined, agent = DEFAULT_ORCHESTRATOR) =>
  sessions?.find((session) => session.orchestrator === true && session.profile === agent);

export function orchestratorMood(sessions: readonly SessionView[] | undefined, agent = DEFAULT_ORCHESTRATOR, ready = true): OrchestratorMood {
  if (!ready) return "unavailable";
  const phase = orchestratorSession(sessions, agent)?.phase;
  if (!phase || phase._tag === "closed") return "idle";
  if (phase._tag !== "working") return "listening";
  return phase.doing.action === "speaking_text" ? "speaking" : "thinking";
}

/** Listens to the live events; returns how to stop. Invokes `connected` on link reconnects or transport swaps (not redundantly on initial subscribe). */
export function subscribeLive(l: (e: LiveEvent) => void, connected?: () => void) {
  let offLive = transport().live(l);
  let wasOpen = slices.link() === "open";
  const offLink = connected
    ? slices.subscribeLink(() => {
        const isOpen = slices.link() === "open";
        if (isOpen && !wasOpen) {
          connected();
        }
        wasOpen = isOpen;
      })
    : undefined;
  const offTransport = onTransportChange(() => {
    offLive();
    offLive = transport().live(l);
    wasOpen = slices.link() === "open";
    connected?.();
  });
  return () => {
    offLink?.();
    offTransport();
    offLive();
  };
}

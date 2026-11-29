import { computed, effect, lifecycle, platform, signal, untracked, UrlScheme, wakeCount, type Accessor, type Signal } from "nsh";
import { Haptics, type HapticImpact, type HapticNotification } from "nsh/mobile";
import { z } from "zod";

import { t } from "@vibevalley/i18n";
import type {
  BoardSlice,
  CollabSlice,
  InboxItem,
  InboxSlice,
  RemotePlatform,
  SessionEvent,
  SessionInteractionRequest,
  SessionPermissionRequest,
  SessionsSlice,
  SessionWatchEvent,
} from "@vibevalley/protocol";
import { BizCode } from "@vibevalley/protocol/api";
import {
  createHttpRemoteTransport,
  normalizeServerUrl,
  pairWithServer,
  parsePairUrl,
  type HttpRemoteTransport,
  type RemoteConnectionState,
  type RemoteEnvelope,
} from "@vibevalley/protocol/remote";
import { SessionWatchEvent as SessionWatchEventSchema } from "@vibevalley/protocol/schema";
import { EMPTY_SESSION_WATCH_STATE, type SessionWatchState } from "@vibevalley/protocol/store";

import {
  clearAllNotifications,
  encodeInboxNotificationId,
  encodeInteractionNotificationId,
  encodePermissionNotificationId,
  isHighPriorityInboxKind,
  requestNotificationPermissionSafe,
  showLocalNotification,
  syncAppBadge,
} from "./notifications";
import { clearCredentials, createSecureTokenStore, loadCredentials, saveCredentials, type SecureTokenStore, type StoredCredentials } from "./storage";

export type { SessionWatchState };

export interface PendingPermissionItem {
  readonly sessionId: string;
  readonly sessionName: string;
  readonly request: SessionPermissionRequest;
}

export interface PendingInteractionItem {
  readonly sessionId: string;
  readonly sessionName: string;
  readonly request: SessionInteractionRequest;
}

export interface RemoteSessionOptions {
  readonly fetch?: typeof fetch;
  readonly tokenStore?: SecureTokenStore;
}

export interface RemoteSession {
  readonly credentials: Accessor<StoredCredentials | undefined>;
  readonly ready: Accessor<boolean>;
  readonly connectionState: Accessor<RemoteConnectionState>;
  readonly pairing: Accessor<boolean>;
  readonly pairError: Accessor<string | undefined>;
  readonly inbox: Accessor<InboxSlice | undefined>;
  readonly collab: Accessor<CollabSlice | undefined>;
  readonly sessions: Accessor<SessionsSlice | undefined>;
  readonly board: Accessor<BoardSlice | undefined>;
  readonly pendingPermissions: Accessor<readonly PendingPermissionItem[]>;
  readonly pendingInteractions: Accessor<readonly PendingInteractionItem[]>;
  readonly unreadInboxCount: Accessor<number>;
  readonly machineLabel: (machineId: string | undefined) => string | undefined;
  readonly sessionWatchState: (sessionId: string) => SessionWatchState;
  readonly ensureSessionWatch: (sessionId: string) => () => void;
  readonly pair: (rawUrl: string, code: string, deviceName: string) => Promise<boolean>;
  readonly reconnect: () => void;
  readonly disconnect: () => Promise<void>;
  readonly call: (op: string, payload?: unknown, options?: { readonly signal?: AbortSignal }) => Promise<RemoteEnvelope>;
  readonly subscribe: (name: string, payload: unknown, on: (event: unknown) => void, ended: (why: RemoteEnvelope | null) => void) => () => void;
  readonly dispose: () => void;
}

const EMPTY_WATCH_STATE: SessionWatchState = EMPTY_SESSION_WATCH_STATE;

function isStrictlyAscendingEvents(events: readonly SessionEvent[]): boolean {
  for (let i = 1; i < events.length; i++) {
    if (events[i].seq <= events[i - 1].seq) return false;
  }
  return true;
}

/**
 * Merges session transcript events by `(seq, revision)`, fast-pathing append-only
 * and tail-revision streaming deltas without `O(M log M)` sorting.
 */
export function mergeSessionEventsFast(existing: readonly SessionEvent[], incoming: readonly SessionEvent[]): readonly SessionEvent[] {
  if (incoming.length === 0) return existing;
  if (incoming.length === 1) {
    const ev = incoming[0];
    if (existing.length === 0) return [ev];
    const last = existing[existing.length - 1];
    if (ev.seq > last.seq) {
      return [...existing, ev];
    }
    if (ev.seq === last.seq) {
      if (ev.revision < last.revision) return existing;
      const next = existing.slice();
      next[next.length - 1] = ev;
      return next;
    }
  } else if (isStrictlyAscendingEvents(incoming)) {
    if (existing.length === 0) return incoming;
    if (incoming[0].seq > existing[existing.length - 1].seq) {
      return [...existing, ...incoming];
    }
  }

  const bySeq = new Map<number, SessionEvent>();
  for (let i = 0; i < existing.length; i++) {
    const ev = existing[i];
    bySeq.set(ev.seq, ev);
  }
  let changed = false;
  for (let i = 0; i < incoming.length; i++) {
    const ev = incoming[i];
    const prev = bySeq.get(ev.seq);
    if (!prev || ev.revision >= prev.revision) {
      bySeq.set(ev.seq, ev);
      changed = true;
    }
  }
  if (!changed) return existing;
  return [...bySeq.values()].toSorted((a, b) => a.seq - b.seq);
}

function upsertByRequestId<T extends { readonly requestId: string }>(list: readonly T[], req: T): T[] {
  const next = list.filter((item) => item.requestId !== req.requestId);
  next.push(req);
  return next;
}

function sameRequestList<T extends { readonly requestId: string }>(a: readonly T[], b: readonly T[]): boolean {
  if (a === b) return true;
  if (a.length !== b.length) return false;
  for (let i = 0; i < a.length; i++) {
    if (a[i].requestId !== b[i].requestId) return false;
  }
  return true;
}

function applySessionWatchEventFast(prev: SessionWatchState, event: SessionWatchEvent): SessionWatchState {
  switch (event.kind) {
    case "state":
      return {
        ...prev,
        session: event.session,
        pendingPermissions: event.pendingPermissions,
        pendingInteractions: event.pendingInteractions,
        missing: false,
      };
    case "history": {
      const nextEvents = mergeSessionEventsFast(prev.events, event.events);
      if (nextEvents === prev.events) return prev;
      return {
        ...prev,
        events: nextEvents,
      };
    }
    case "event": {
      const nextEvents = mergeSessionEventsFast(prev.events, [event.event]);
      let nextPermissions = prev.pendingPermissions;
      let nextInteractions = prev.pendingInteractions;
      if (event.event.type === "permission/request" && event.event.permission) {
        nextPermissions = upsertByRequestId(nextPermissions, event.event.permission);
      } else if (event.event.type === "permission/resolved" && event.event.permission) {
        const resolvedId = event.event.permission.requestId;
        if (nextPermissions.some((item) => item.requestId === resolvedId)) {
          nextPermissions = nextPermissions.filter((item) => item.requestId !== resolvedId);
        }
      } else if (event.event.type === "interaction/request" && event.event.interaction) {
        nextInteractions = upsertByRequestId(nextInteractions, event.event.interaction);
      } else if (event.event.type === "interaction/resolved" && event.event.interactionResolution) {
        const resolvedId = event.event.interactionResolution.requestId;
        if (nextInteractions.some((item) => item.requestId === resolvedId)) {
          nextInteractions = nextInteractions.filter((item) => item.requestId !== resolvedId);
        }
      }
      if (nextEvents === prev.events && nextPermissions === prev.pendingPermissions && nextInteractions === prev.pendingInteractions) {
        return prev;
      }
      return {
        ...prev,
        events: nextEvents,
        pendingPermissions: nextPermissions,
        pendingInteractions: nextInteractions,
      };
    }
    case "missing":
      return prev.missing ? prev : { ...prev, missing: true };
  }
}

export const errorMessage = (err: unknown): string => (err instanceof Error ? err.message : String(err));

export function hapticNotification(kind: HapticNotification): void {
  try {
    Haptics.notification(kind);
  } catch {
    // Haptics are unavailable in headless tests or non-mobile hosts.
  }
}

export function hapticImpact(style: HapticImpact = "light"): void {
  try {
    Haptics.impact(style);
  } catch {
    // Haptics are unavailable in headless tests or non-mobile hosts.
  }
}

export function hapticSelection(): void {
  try {
    Haptics.selection();
  } catch {
    // Haptics are unavailable in headless tests or non-mobile hosts.
  }
}

export function defaultDeviceName(): string {
  switch (platform.os) {
    case "ios":
      return "iPhone";
    case "android":
      return "Android";
    case "macos":
    case "windows":
    case "linux":
    case "web":
      return "Mobile";
  }
}

function currentRemotePlatform(): RemotePlatform {
  switch (platform.os) {
    case "ios":
      return "ios";
    case "android":
      return "android";
    case "macos":
    case "windows":
    case "linux":
    case "web":
      return "other";
  }
}

function isValidHttpUrl(url: string): boolean {
  if (url === "") return false;
  try {
    const parsed = new URL(url);
    return (parsed.protocol === "http:" || parsed.protocol === "https:") && parsed.host !== "";
  } catch {
    return false;
  }
}

const RespondRefSchema = z.object({
  id: z.string(),
  requestId: z.string(),
});

export function createRemoteSession(options?: RemoteSessionOptions): RemoteSession {
  const tokenStore = options?.tokenStore ?? createSecureTokenStore();
  const credentials = signal<StoredCredentials | undefined>(undefined);
  const ready = signal(false);
  const connectionState = signal<RemoteConnectionState>("offline");
  const pairing = signal(false);
  const pairError = signal<string | undefined>(undefined);
  const inbox = signal<InboxSlice | undefined>(undefined);
  const collab = signal<CollabSlice | undefined>(undefined);
  const sessions = signal<SessionsSlice | undefined>(undefined);
  const board = signal<BoardSlice | undefined>(undefined);
  const watchStates = new Map<string, SessionWatchState>();
  const watchSignals = new Map<string, Signal<SessionWatchState>>();
  const attentionVersion = signal(0);

  let transport: HttpRemoteTransport | undefined;
  let pairController: AbortController | undefined;
  let sliceStops: (() => void)[] = [];
  const watchRefs = new Map<string, { count: number; stop: () => void }>();
  const bgWatchStops = new Map<string, () => void>();
  const pendingTasks = new Set<Promise<unknown>>();
  const notifiedIds = new Set<string>();
  const watchedBefore = new Set<string>();
  let inboxBootstrapped = false;
  let transportSuspended = false;
  let disposed = false;
  let deepLinkStarted = false;

  const ensureWatchSignal = (sessionId: string): Signal<SessionWatchState> => {
    let sig = watchSignals.get(sessionId);
    if (!sig) {
      sig = signal<SessionWatchState>(watchStates.get(sessionId) ?? EMPTY_WATCH_STATE);
      watchSignals.set(sessionId, sig);
    }
    return sig;
  };

  const trackTask = <T>(promise: Promise<T>): Promise<T> => {
    pendingTasks.add(promise);
    void promise.finally(() => {
      pendingTasks.delete(promise);
    });
    return promise;
  };

  const sessionNameFor = (sessionId: string): string => {
    const watchName = watchStates.get(sessionId)?.session?.name;
    if (watchName) return watchName;
    const listName = (sessions()?.sessions ?? []).find((s) => s.id === sessionId)?.name;
    return listName ?? sessionId;
  };

  const notifyPermissionRequest = (sessionId: string, req: SessionPermissionRequest, sessionName?: string) => {
    const id = encodePermissionNotificationId(sessionId, req.requestId);
    if (notifiedIds.has(id)) return;
    notifiedIds.add(id);
    const title = sessionName ?? sessionNameFor(sessionId);
    void trackTask(showLocalNotification({ id, title, body: req.summary || req.tool }));
  };

  const notifyInteractionRequest = (sessionId: string, req: SessionInteractionRequest, sessionName?: string) => {
    const id = encodeInteractionNotificationId(sessionId, req.requestId);
    if (notifiedIds.has(id)) return;
    notifiedIds.add(id);
    const title = sessionName ?? sessionNameFor(sessionId);
    void trackTask(showLocalNotification({ id, title, body: req.question }));
  };

  const notifyInboxItem = (item: InboxItem) => {
    if (!isHighPriorityInboxKind(item.kind)) return;
    const id = encodeInboxNotificationId(item);
    if (notifiedIds.has(id)) return;
    notifiedIds.add(id);
    void trackTask(
      showLocalNotification({
        id,
        title: item.words.title || item.who,
        body: item.words.body || item.text,
      }),
    );
  };

  const processInboxNotifications = (frame: InboxSlice) => {
    if (!inboxBootstrapped) {
      inboxBootstrapped = true;
      for (const item of frame.items) {
        notifiedIds.add(encodeInboxNotificationId(item));
      }
      return;
    }
    for (const item of frame.items) {
      notifyInboxItem(item);
    }
  };

  const processWatchNotifications = (sessionId: string, event: SessionWatchEvent) => {
    switch (event.kind) {
      case "state": {
        const seenSession = watchedBefore.has(sessionId);
        watchedBefore.add(sessionId);
        for (const req of event.pendingPermissions) {
          if (seenSession) notifyPermissionRequest(sessionId, req, event.session.name);
          else notifiedIds.add(encodePermissionNotificationId(sessionId, req.requestId));
        }
        for (const req of event.pendingInteractions) {
          if (seenSession) notifyInteractionRequest(sessionId, req, event.session.name);
          else notifiedIds.add(encodeInteractionNotificationId(sessionId, req.requestId));
        }
        break;
      }
      case "event":
        if (event.event.type === "permission/request" && event.event.permission) {
          notifyPermissionRequest(sessionId, event.event.permission);
        } else if (event.event.type === "interaction/request" && event.event.interaction) {
          notifyInteractionRequest(sessionId, event.event.interaction);
        }
        break;
      case "history":
      case "missing":
        break;
    }
  };

  const updateWatchState = (sessionId: string, updater: (prev: SessionWatchState) => SessionWatchState) => {
    const prev = watchStates.get(sessionId) ?? EMPTY_WATCH_STATE;
    const next = updater(prev);
    if (next === prev) return;
    watchStates.set(sessionId, next);
    watchSignals.get(sessionId)?.set(next);

    const permsChanged = !sameRequestList(prev.pendingPermissions, next.pendingPermissions);
    const interactionsChanged = !sameRequestList(prev.pendingInteractions, next.pendingInteractions);
    const hasPending = next.pendingPermissions.length > 0 || next.pendingInteractions.length > 0;
    const nameChanged = hasPending && prev.session?.name !== next.session?.name;
    if (permsChanged || interactionsChanged || nameChanged) {
      attentionVersion.update((v) => v + 1);
    }
  };

  const ensureSessionWatch = (sessionId: string): (() => void) => {
    if (disposed || !transport) return () => {};
    const existing = watchRefs.get(sessionId);
    if (existing) {
      existing.count++;
    } else {
      const activeTransport = transport;
      const stop = activeTransport.subscribe(
        "session.watch",
        { id: sessionId },
        (raw) => {
          if (disposed || transport !== activeTransport) return;
          const parsed = SessionWatchEventSchema.safeParse(raw);
          if (parsed.success) {
            updateWatchState(sessionId, (prev) => applySessionWatchEventFast(prev, parsed.data));
            processWatchNotifications(sessionId, parsed.data);
          } else {
            console.warn("[mobile/session] dropped malformed session.watch event", sessionId, parsed.error.issues);
          }
        },
        () => {
          // Subscription ended; state stays cached until explicitly closed or re-opened.
        },
      );
      watchRefs.set(sessionId, { count: 1, stop });
    }

    let released = false;
    return () => {
      if (released) return;
      released = true;
      const entry = watchRefs.get(sessionId);
      if (!entry) return;
      entry.count--;
      if (entry.count <= 0) {
        watchRefs.delete(sessionId);
        entry.stop();
      }
    };
  };

  const reconcileBackgroundWatches = () => {
    if (disposed || !transport) return;
    const desired = new Set<string>();
    const sessionList = sessions()?.sessions ?? [];
    for (const s of sessionList) {
      if (s.phase._tag === "working") desired.add(s.id);
    }
    const inboxItems = inbox()?.items ?? [];
    for (const item of inboxItems) {
      switch (item.target.kind) {
        case "session":
          desired.add(item.target.id);
          break;
        case "runtime":
          if (item.target.sessionId !== undefined) desired.add(item.target.sessionId);
          break;
        case "issue":
        case "chat":
          break;
      }
    }
    for (const [id, stop] of [...bgWatchStops.entries()]) {
      if (!desired.has(id)) {
        bgWatchStops.delete(id);
        stop();
      }
    }
    for (const id of desired) {
      if (!bgWatchStops.has(id)) {
        bgWatchStops.set(id, ensureSessionWatch(id));
      }
    }
  };

  const teardownTransport = () => {
    for (const stop of bgWatchStops.values()) stop();
    bgWatchStops.clear();
    for (const entry of watchRefs.values()) entry.stop();
    watchRefs.clear();
    for (const stop of sliceStops) stop();
    sliceStops = [];
    if (transport) {
      transport.close();
      transport = undefined;
    }
    transportSuspended = false;
    inboxBootstrapped = false;
    notifiedIds.clear();
    watchedBefore.clear();
    inbox.set(undefined);
    collab.set(undefined);
    sessions.set(undefined);
    board.set(undefined);
    const hadWatchStates = watchStates.size > 0;
    watchStates.clear();
    for (const sig of watchSignals.values()) {
      sig.set(EMPTY_WATCH_STATE);
    }
    watchSignals.clear();
    if (hadWatchStates) {
      attentionVersion.update((v) => v + 1);
    }
  };

  const connectWith = (creds: StoredCredentials) => {
    teardownTransport();
    if (disposed) return;
    connectionState.set("connecting");
    const next = createHttpRemoteTransport({
      baseUrl: creds.baseUrl,
      token: creds.token,
      ...(options?.fetch ? { fetch: options.fetch } : {}),
      onConnectionChange: (state) => {
        if (!disposed) connectionState.set(state);
      },
      onDecodeError: (error) => {
        console.warn(`[mobile/session] remote decode error (${error.stream}:${error.topic}): ${error.reason}`);
      },
    });
    if (lifecycle() === "background") {
      transportSuspended = true;
      next.suspend();
    } else {
      transportSuspended = false;
    }
    transport = next;
    sliceStops = [
      next.slice("inbox", (frame) => {
        if (disposed || transport !== next) return;
        inbox.set(frame);
        processInboxNotifications(frame);
        reconcileBackgroundWatches();
      }),
      next.slice("collab", (frame) => {
        if (disposed || transport !== next) return;
        collab.set(frame);
      }),
      next.slice("sessions", (frame) => {
        if (disposed || transport !== next) return;
        sessions.set(frame);
        reconcileBackgroundWatches();
      }),
      next.slice("board", (frame) => {
        if (disposed || transport !== next) return;
        board.set(frame);
      }),
    ];
  };

  const abortPendingPair = () => {
    if (pairController && !pairController.signal.aborted) {
      pairController.abort();
    }
    pairController = undefined;
  };

  const pair = async (rawUrl: string, code: string, deviceName: string): Promise<boolean> => {
    const normalizedUrl = normalizeServerUrl(rawUrl);
    const trimmedCode = code.trim();
    const trimmedName = deviceName.trim();
    if (!isValidHttpUrl(normalizedUrl) || trimmedCode === "" || trimmedName === "") {
      pairError.set(t("web.remote.mobile.invalidInput"));
      hapticNotification("error");
      return false;
    }

    abortPendingPair();
    const controller = new AbortController();
    pairController = controller;
    pairing.set(true);
    pairError.set(undefined);
    try {
      const result = await pairWithServer(
        normalizedUrl,
        {
          code: trimmedCode,
          deviceName: trimmedName,
          platform: currentRemotePlatform(),
        },
        options?.fetch,
        { signal: controller.signal },
      );
      if (disposed || controller.signal.aborted) return false;
      const stored: StoredCredentials = {
        baseUrl: normalizedUrl,
        token: result.token,
        deviceName: result.device.name || trimmedName,
        serverName: result.serverName,
      };
      await saveCredentials(stored, tokenStore);
      if (disposed || controller.signal.aborted) return false;
      credentials.set(stored);
      ready.set(true);
      connectWith(stored);
      void trackTask(requestNotificationPermissionSafe());
      hapticNotification("success");
      return true;
    } catch (err: unknown) {
      if (!disposed && !controller.signal.aborted) {
        pairError.set(errorMessage(err));
        hapticNotification("error");
      }
      return false;
    } finally {
      if (pairController === controller) {
        pairController = undefined;
        if (!disposed) pairing.set(false);
      }
    }
  };

  const reconnect = () => {
    if (disposed) return;
    const creds = untracked(credentials);
    if (!creds) return;
    hapticImpact("light");
    if (!transport || untracked(connectionState) === "unauthorized") {
      connectWith(creds);
      return;
    }
    transportSuspended = false;
    transport.resume();
  };

  const disconnect = async (): Promise<void> => {
    abortPendingPair();
    teardownTransport();
    await clearCredentials(tokenStore);
    void trackTask(syncAppBadge(0));
    void trackTask(clearAllNotifications());
    if (disposed) return;
    credentials.set(undefined);
    pairError.set(undefined);
    connectionState.set("offline");
  };

  const call: RemoteSession["call"] = async (op, payload, callOptions) => {
    if (!transport) {
      return {
        bizCode: BizCode.ServiceUnavailable,
        message: t("web.remote.state.offline"),
      };
    }
    const envelope = await transport.call(op, payload, callOptions);
    if (envelope.bizCode === 0) {
      const ref = RespondRefSchema.safeParse(payload);
      if (ref.success) {
        const { id: targetId, requestId: reqId } = ref.data;
        if (op === "session.respondPermission") {
          updateWatchState(targetId, (prev) => ({
            ...prev,
            pendingPermissions: prev.pendingPermissions.filter((item) => item.requestId !== reqId),
          }));
        } else if (op === "session.respondInteraction") {
          updateWatchState(targetId, (prev) => ({
            ...prev,
            pendingInteractions: prev.pendingInteractions.filter((item) => item.requestId !== reqId),
          }));
        }
      }
    }
    return envelope;
  };

  const subscribe: RemoteSession["subscribe"] = (name, payload, on, ended) => {
    if (!transport) {
      queueMicrotask(() => {
        if (!disposed) {
          ended({
            bizCode: BizCode.ServiceUnavailable,
            message: t("web.remote.state.offline"),
          });
        }
      });
      return () => {};
    }
    return transport.subscribe(name, payload, on, ended);
  };

  const sessionNames = computed(() => new Map<string, string>((sessions()?.sessions ?? []).map((s) => [s.id, s.name] as const)));
  const machineNames = computed(() => new Map<string, string>((sessions()?.machines ?? []).map((m) => [m.id, m.name] as const)));
  const machineLabel = (machineId: string | undefined): string | undefined => {
    if (machineId === undefined || machineId === "") return undefined;
    return machineNames().get(machineId) ?? machineId;
  };

  const pendingPermissions = computed<readonly PendingPermissionItem[]>(() => {
    void attentionVersion();
    const names = sessionNames();
    const items: PendingPermissionItem[] = [];
    for (const [sessionId, state] of watchStates) {
      if (state.pendingPermissions.length === 0) continue;
      const sessionName = state.session?.name ?? names.get(sessionId) ?? sessionId;
      for (const request of state.pendingPermissions) {
        items.push({ sessionId, sessionName, request });
      }
    }
    return items;
  });

  const pendingInteractions = computed<readonly PendingInteractionItem[]>(() => {
    void attentionVersion();
    const names = sessionNames();
    const items: PendingInteractionItem[] = [];
    for (const [sessionId, state] of watchStates) {
      if (state.pendingInteractions.length === 0) continue;
      const sessionName = state.session?.name ?? names.get(sessionId) ?? sessionId;
      for (const request of state.pendingInteractions) {
        items.push({ sessionId, sessionName, request });
      }
    }
    return items;
  });

  const unreadInboxCount = computed<number>(() => pendingPermissions().length + pendingInteractions().length + (inbox()?.items.length ?? 0));

  let lastBadgeSynced: number | undefined;
  effect(() => {
    const isPaired = credentials() !== undefined;
    const count = isPaired ? unreadInboxCount() : 0;
    if (disposed || count === lastBadgeSynced) return;
    lastBadgeSynced = count;
    void trackTask(syncAppBadge(count));
  });

  effect(() => {
    const state = lifecycle();
    if (disposed) return;
    if (state === "background") {
      if (!transportSuspended) {
        transportSuspended = true;
        transport?.suspend();
      }
      return;
    }
    if (state === "active" && transportSuspended) {
      transportSuspended = false;
      transport?.resume();
    }
  });

  let lastWakeCount = wakeCount();
  effect(() => {
    const count = wakeCount();
    if (disposed || count === lastWakeCount) return;
    lastWakeCount = count;
    if (lifecycle() !== "background") {
      transportSuspended = false;
      transport?.resume();
    }
  });

  const sessionWatchState = (sessionId: string): SessionWatchState => ensureWatchSignal(sessionId)();

  const stopUrlScheme = UrlScheme.on("open", ({ url }) => {
    const parsed = parsePairUrl(url);
    if (!parsed) return;
    deepLinkStarted = true;
    void trackTask(pair(parsed.url, parsed.code, defaultDeviceName()));
  });

  void trackTask(
    loadCredentials(tokenStore)
      .then((stored) => {
        if (disposed) return;
        if (stored && !deepLinkStarted && credentials() === undefined) {
          credentials.set(stored);
          connectWith(stored);
        }
        ready.set(true);
      })
      .catch((err: unknown) => {
        console.warn("[mobile/session] failed to load stored credentials", err);
        if (!disposed) ready.set(true);
      }),
  );

  const dispose = () => {
    if (disposed) return;
    disposed = true;
    abortPendingPair();
    stopUrlScheme();
    teardownTransport();
  };

  return {
    credentials,
    ready,
    connectionState,
    pairing,
    pairError,
    inbox,
    collab,
    sessions,
    board,
    pendingPermissions,
    pendingInteractions,
    unreadInboxCount,
    machineLabel,
    sessionWatchState,
    ensureSessionWatch,
    pair,
    reconnect,
    disconnect,
    call,
    subscribe,
    dispose,
  };
}

import { computed, effect, lifecycle, platform, signal, untracked, UrlScheme, wakeCount, type Accessor, type Signal } from "nsh";
import { Haptics, type HapticImpact, type HapticNotification } from "nsh/mobile";

import { t } from "@vibevalley/i18n";
import type {
  BoardSlice,
  CollabSlice,
  InboxItem,
  InboxSlice,
  RemotePlatform,
  SessionInteractionRequest,
  SessionPermissionRequest,
  SessionRespondInteractionInput,
  SessionRespondPermissionInput,
  SessionsSlice,
  SessionWatchEvent,
  Transport,
} from "@vibevalley/protocol";
import { reasonOfError, VibeValleyApi } from "@vibevalley/protocol";
import { BizCode } from "@vibevalley/protocol/api";
import {
  createHttpRemoteTransport,
  normalizeServerUrl,
  pairWithServer,
  parsePairUrl,
  type HttpRemoteTransport,
  type RemoteConnectionState,
} from "@vibevalley/protocol/remote";
import { applySessionWatchEvent, EMPTY_SESSION_WATCH_STATE, type SessionWatchState } from "@vibevalley/protocol/store";

import { installMobileLogger, logMobile } from "./logger";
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
  /** The generated API over the link: typed inputs and answers, a refusal thrown as a VibeValleyApiError. */
  readonly api: VibeValleyApi;
  /** Answers a session's permission request and drops it from the pending list once the server took the answer. */
  readonly respondPermission: (input: SessionRespondPermissionInput) => Promise<void>;
  /** Answers a session's interaction request and drops it from the pending list once the server took the answer. */
  readonly respondInteraction: (input: SessionRespondInteractionInput) => Promise<void>;
  readonly subscribe: Transport["subscribe"];
  /** Mints (with short-lived local cache) a resource-scoped signed URL for a binary media/attachment route without exposing the device token. */
  readonly signMediaUrl: (path: string) => Promise<string | undefined>;
  readonly dispose: () => void;
}

const EMPTY_WATCH_STATE: SessionWatchState = EMPTY_SESSION_WATCH_STATE;

/** Whether two pending lists hold the same requests in the same order (the attention badge only moves when they differ). */
function sameRequestList<T extends { readonly requestId: string }>(a: readonly T[], b: readonly T[]): boolean {
  return a === b || (a.length === b.length && a.every((item, i) => item.requestId === b[i]?.requestId));
}

export const errorMessage = reasonOfError;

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

export function createRemoteSession(options?: RemoteSessionOptions): RemoteSession {
  installMobileLogger();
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
        (event) => {
          if (disposed || transport !== activeTransport) return;
          updateWatchState(sessionId, (prev) => applySessionWatchEvent(prev, event));
          processWatchNotifications(sessionId, event);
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

  const signedMediaCache = new Map<string, { readonly url: string; readonly expiresAt: number }>();
  const TOKEN_ROTATE_WINDOW_MS = 14 * 24 * 60 * 60 * 1000;
  const SIGNED_URL_REFRESH_BUFFER_MS = 30_000;
  let rotationInFlight = false;

  const maybeRotateTokenSilently = (creds: StoredCredentials, activeTransport: Transport) => {
    if (rotationInFlight || disposed) return;
    rotationInFlight = true;
    void trackTask(
      (async () => {
        try {
          const whoami = await api.remote.whoami();
          const expiresAt = whoami.device?.expiresAt;
          if (disposed || transport !== activeTransport || expiresAt === undefined) return;
          if (expiresAt - Date.now() > TOKEN_ROTATE_WINDOW_MS) return;
          const rotated = await api.remote.device.rotate();
          if (disposed || transport !== activeTransport) return;
          const updated: StoredCredentials = {
            ...creds,
            token: rotated.token,
            deviceName: rotated.device.name || creds.deviceName,
          };
          await saveCredentials(updated, tokenStore);
          if (disposed || transport !== activeTransport) return;
          credentials.set(updated);
          connectWith(updated);
        } catch (err: unknown) {
          console.warn("[mobile/session] silent token rotation skipped", err);
        } finally {
          rotationInFlight = false;
        }
      })(),
    );
  };

  const signMediaUrl = async (path: string): Promise<string | undefined> => {
    if (disposed) return undefined;
    const creds = untracked(credentials);
    if (!creds || !transport) return undefined;
    const normalizedPath = path.trim();
    if (normalizedPath === "") return undefined;
    const cached = signedMediaCache.get(normalizedPath);
    if (cached && cached.expiresAt - Date.now() > SIGNED_URL_REFRESH_BUFFER_MS) {
      return cached.url;
    }
    try {
      const signed = await api.remote.media.sign({ path: normalizedPath });
      signedMediaCache.set(normalizedPath, { url: signed.url, expiresAt: signed.expiresAt });
      return signed.url;
    } catch {
      return undefined;
    }
  };

  const connectWith = (creds: StoredCredentials) => {
    teardownTransport();
    signedMediaCache.clear();
    if (disposed) return;
    connectionState.set("connecting");
    const next = createHttpRemoteTransport({
      baseUrl: creds.baseUrl,
      token: creds.token,
      ...(options?.fetch ? { fetch: options.fetch } : {}),
      onConnectionChange: (state) => {
        if (!disposed) {
          connectionState.set(state);
          if (state === "connected") {
            maybeRotateTokenSilently(creds, next);
          }
        }
      },
      onDecodeError: (error) => {
        logMobile("warn", "mobile/session", `remote decode error (${error.stream}:${error.topic}): ${error.reason}`);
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

  const call: Transport["call"] = async (op, payload, callOptions) =>
    transport ? transport.call(op, payload, callOptions) : { bizCode: BizCode.ServiceUnavailable, message: t("web.remote.state.offline") };
  const api = VibeValleyApi.over(call);

  const respondPermission: RemoteSession["respondPermission"] = async (input) => {
    await api.session.respondPermission(input);
    updateWatchState(input.id, (prev) => ({
      ...prev,
      pendingPermissions: prev.pendingPermissions.filter((item) => item.requestId !== input.requestId),
    }));
  };

  const respondInteraction: RemoteSession["respondInteraction"] = async (input) => {
    await api.session.respondInteraction(input);
    updateWatchState(input.id, (prev) => ({
      ...prev,
      pendingInteractions: prev.pendingInteractions.filter((item) => item.requestId !== input.requestId),
    }));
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

  const unreadInboxCount = computed<number>(() => {
    const actionableInbox = (inbox()?.items ?? []).filter((item) => item.target.kind !== "chat").length;
    return pendingPermissions().length + pendingInteractions().length + actionableInbox;
  });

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
    api,
    respondPermission,
    respondInteraction,
    subscribe,
    signMediaUrl,
    dispose,
  };
}

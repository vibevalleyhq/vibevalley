// Which host the page runs in. Inside the app the page is a hosted view and the host's calls are the generated
// `api.host.*` ops; without a host (headless tests and stories) it is the plain browser host, which can do none of it.
import type {
  HostAppletInstallPayload,
  HostCapturedImage,
  HostCaptureWebViewPayload,
  HostCommandLineState,
  HostMotionChoice,
  HostNotifyPayload,
  HostOpeningPayload,
  HostThemeChoice,
  HostTrayPayload,
  Locale,
  AppletOpenResult,
  AppletRemoveResult,
  NoteAppletInfo,
  UpdateState,
} from "@vibevalley/protocol";

import { api, background } from "./api";
import { deadline, onHostEvent } from "./bridge";
import { hasHostView } from "./hostParams";
import { reportIgnored } from "./uiLogger";

export interface Updates {
  readonly watch: (fn: (state: UpdateState) => void) => () => void;
  readonly check: () => Promise<void>;
  readonly install: () => Promise<void>;
}

export interface CommandLine {
  readonly state: () => Promise<HostCommandLineState>;
  readonly install: () => Promise<HostCommandLineState>;
  readonly remove: () => Promise<HostCommandLineState>;
  /** Installs over a file another installation left at the link; asked for only after the user confirms. */
  readonly replace: () => Promise<HostCommandLineState>;
}

export interface NoteApplets {
  readonly list: () => Promise<readonly NoteAppletInfo[]>;
  readonly install: (input: HostAppletInstallPayload) => Promise<NoteAppletInfo>;
  readonly uninstall: (noteId: string) => Promise<AppletRemoveResult>;
  readonly open: (noteId: string) => Promise<AppletOpenResult>;
}

/** What the host can do for the page; the browser host (tests, stories) can do none of the optional parts. */
export interface Host {
  readonly name: "desktop" | "browser";
  readonly notify?: (notice: HostNotifyPayload) => Promise<void>;
  readonly tray?: (summary: HostTrayPayload) => Promise<void>;
  readonly locale?: (locale: Locale) => void;
  readonly reveal?: (path: string) => void;
  readonly theme?: (theme: HostThemeChoice) => void;
  readonly motion?: (choice: HostMotionChoice) => void;
  /** Terminal phases uncover the page. */
  readonly opening?: (opening: HostOpeningPayload) => Promise<void>;
  readonly update?: Updates;
  readonly commandLine?: CommandLine;
  readonly applet?: NoteApplets;
  readonly captureWebView?: (options?: HostCaptureWebViewPayload) => Promise<HostCapturedImage | null>;
}

const UPDATE_FALLBACK_POLL_MS = 60_000;
const BYTES_PER_KB = 1024;
const BYTES_PER_MB = 1024 * 1024;

/** Clamps an update download percentage to a whole number between 0 and 100. */
export function clampUpdatePercent(percent: number): number {
  return Math.max(0, Math.min(100, Math.round(percent)));
}

/** Formats downloaded/total bytes and transfer speed for the update progress UI. */
export function formatUpdateTransfer(info: {
  readonly downloadedBytes?: number | undefined;
  readonly totalBytes?: number | undefined;
  readonly speedBps?: number | undefined;
}): string | undefined {
  const parts: string[] = [];
  const { downloadedBytes, totalBytes, speedBps } = info;
  if (downloadedBytes !== undefined && totalBytes !== undefined && totalBytes > 0) {
    if (totalBytes >= BYTES_PER_MB) {
      parts.push(`${(downloadedBytes / BYTES_PER_MB).toFixed(1)} / ${(totalBytes / BYTES_PER_MB).toFixed(1)} MB`);
    } else {
      parts.push(`${Math.round(downloadedBytes / BYTES_PER_KB)} / ${Math.round(totalBytes / BYTES_PER_KB)} KB`);
    }
  } else if (downloadedBytes !== undefined && downloadedBytes > 0) {
    parts.push(
      downloadedBytes >= BYTES_PER_MB ? `${(downloadedBytes / BYTES_PER_MB).toFixed(1)} MB` : `${Math.max(1, Math.round(downloadedBytes / BYTES_PER_KB))} KB`,
    );
  }
  if (speedBps !== undefined && speedBps > 0) {
    parts.push(speedBps >= BYTES_PER_MB ? `${(speedBps / BYTES_PER_MB).toFixed(1)} MB/s` : `${Math.max(1, Math.round(speedBps / BYTES_PER_KB))} KB/s`);
  }
  return parts.length > 0 ? parts.join(" · ") : undefined;
}

const desktop: Host = (() => {
  const updateRefreshers = new Set<() => Promise<void>>();
  return {
    name: "desktop",
    commandLine: {
      state: () => api.host.cliState(),
      install: () => api.host.cliInstall(),
      remove: () => api.host.cliRemove(),
      replace: () => api.host.cliReplace(),
    },
    applet: {
      list: () => api.host.appletList(),
      install: (input) => api.host.appletInstall(input),
      uninstall: (noteId) => api.host.appletUninstall({ noteId }),
      open: (noteId) => api.host.appletOpen({ noteId }),
    },
    captureWebView: (options) =>
      api.host.captureWebView(options ?? {}, { signal: deadline(8_000) }).catch((err) => {
        reportIgnored("host.captureWebView", err);
        return null;
      }),
    notify: (notice) => api.host.notify(notice),
    tray: (summary) => api.host.tray(summary),
    locale: (locale) => background(api.host.locale(locale)),
    reveal: (path) => background(api.host.reveal(path)),
    theme: (theme) => background(api.host.theme(theme)),
    motion: (choice) => background(api.host.motion(choice)),
    opening: (opening) => api.host.opening(opening),
    update: {
      watch: (listener) => {
        let stopped = false;
        let timer: ReturnType<typeof setTimeout> | undefined;
        let inFlight: Promise<void> | undefined;
        let pushSeq = 0;
        const scheduleRefresh = () => {
          if (timer !== undefined) clearTimeout(timer);
          if (!stopped) timer = setTimeout(() => void poll(), UPDATE_FALLBACK_POLL_MS);
        };
        const poll = async () => {
          if (stopped) return;
          if (timer !== undefined) {
            clearTimeout(timer);
            timer = undefined;
          }
          if (inFlight) return inFlight;
          const seenPush = pushSeq;
          inFlight = (async () => {
            try {
              const state = await api.host
                .updateState({ signal: deadline(5_000) })
                .catch((e: unknown): UpdateState => ({ _tag: "failed", version: "", why: e instanceof Error ? e.message : String(e), kind: "unknown" }));
              if (!stopped && pushSeq === seenPush) listener(state);
            } finally {
              inFlight = undefined;
              scheduleRefresh();
            }
          })();
          return inFlight;
        };
        // The shell pushes every change; polling only covers a push missed while the view slept.
        const pushOff = onHostEvent("update_state", (state) => {
          if (stopped) return;
          pushSeq += 1;
          listener(state);
          scheduleRefresh();
        });
        updateRefreshers.add(poll);
        void poll();
        return () => {
          stopped = true;
          updateRefreshers.delete(poll);
          pushOff();
          if (timer !== undefined) clearTimeout(timer);
        };
      },
      check: async () => {
        try {
          await api.host.updateCheck();
        } finally {
          await Promise.all([...updateRefreshers].map((refresh) => refresh()));
        }
      },
      install: () => api.host.updateInstall(),
    },
  };
})();

const browser: Host = { name: "browser" };

export function currentHost(): Host {
  return hasHostView() ? desktop : browser;
}

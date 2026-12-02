import { host } from "nsh";

import { formatLogArg, type UiLogLevel } from "@vibevalley/protocol/ui";

import { appHistory } from "./router";

export type { UiLogLevel };

export interface UiLogPayload {
  readonly type: "ui_log";
  readonly view: string;
  readonly level: UiLogLevel;
  readonly message: string;
  readonly route?: string;
  readonly source: "console" | "unhandled" | "ignored";
  readonly time: number;
}

type LogArg = unknown;

const MAX_PER_SECOND = 25;
const rateBuckets: Record<UiLogLevel, { sec: number; count: number }> = {
  debug: { sec: 0, count: 0 },
  info: { sec: 0, count: 0 },
  warn: { sec: 0, count: 0 },
  error: { sec: 0, count: 0 },
};

let installed = false;
let forwarding = false;
let activeView = "vv";

function allowLevel(level: UiLogLevel, nowMs: number): boolean {
  const sec = Math.floor(nowMs / 1000);
  const bucket = rateBuckets[level];
  if (bucket.sec !== sec) {
    bucket.sec = sec;
    bucket.count = 0;
  }
  if (bucket.count >= MAX_PER_SECOND) return false;
  bucket.count += 1;
  return true;
}

function currentRoute(): string | undefined {
  try {
    return appHistory.read().pathname;
  } catch {
    return undefined;
  }
}

function postUiLog(level: UiLogLevel, message: string, source: UiLogPayload["source"] = "console"): void {
  if (forwarding || !host.available()) return;
  const now = Date.now();
  if (!allowLevel(level, now)) return;
  forwarding = true;
  try {
    const route = currentRoute();
    const payload: UiLogPayload = {
      type: "ui_log",
      view: activeView,
      level,
      message,
      ...(route ? { route } : {}),
      source,
      time: now,
    };
    host.post("action", payload);
  } catch {
    // Never allow log forwarding to break UI execution.
  } finally {
    forwarding = false;
  }
}

/**
 * Explicit replacement for silent `.catch(() => undefined)` / `.catch(() => {})` handlers:
 * records a debug-level diagnostic entry instead of dropping the failure silently.
 */
export function reportIgnored(reason: string, err: LogArg): undefined {
  postUiLog("debug", `[ignored:${reason}] ${formatLogArg(err)}`, "ignored");
  return undefined;
}

/**
 * Always-on UI error & console.warn/error forwarder: captures uncaught errors,
 * unhandled promise rejections, and console.warn/error into `desktop.log` even when
 * VDP is disabled.
 */
export function installUiErrorLogging(view?: string): () => void {
  if (view) activeView = view;
  if (installed) return () => {};
  installed = true;

  const origWarn = console.warn;
  const origError = console.error;

  console.warn = (...args: LogArg[]) => {
    origWarn.apply(console, args);
    postUiLog("warn", args.map(formatLogArg).join(" "), "console");
  };
  console.error = (...args: LogArg[]) => {
    origError.apply(console, args);
    postUiLog("error", args.map(formatLogArg).join(" "), "console");
  };

  const hasWindowEvents = typeof window !== "undefined" && typeof window.addEventListener === "function";
  const onError = (ev: Event) => {
    const rec: object = ev;
    const msg =
      "error" in rec && rec.error !== undefined
        ? formatLogArg(rec.error)
        : "message" in rec && rec.message !== undefined
          ? formatLogArg(rec.message)
          : formatLogArg(ev);
    postUiLog("error", `Uncaught error: ${msg}`, "unhandled");
  };
  const onRejection = (ev: Event) => {
    const rec: object = ev;
    const reason = "reason" in rec ? rec.reason : ev;
    postUiLog("error", `Unhandled rejection: ${formatLogArg(reason)}`, "unhandled");
  };
  if (hasWindowEvents) {
    window.addEventListener("error", onError);
    window.addEventListener("unhandledrejection", onRejection);
  }

  return () => {
    console.warn = origWarn;
    console.error = origError;
    if (hasWindowEvents) {
      window.removeEventListener("error", onError);
      window.removeEventListener("unhandledrejection", onRejection);
    }
    installed = false;
  };
}

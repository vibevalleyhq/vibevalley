import { Storage } from "nsh";

import { formatLogArg, reportIgnored, setLogSink, type UiLogLevel } from "@vibevalley/protocol";

export { reportIgnored };

type LogArg = unknown;

function isUiLogLevel(value: LogArg): value is UiLogLevel {
  return value === "debug" || value === "info" || value === "warn" || value === "error";
}

function parseMobileLogList(value: LogArg): MobileLogEntry[] | undefined {
  if (!Array.isArray(value)) return undefined;
  const out: MobileLogEntry[] = [];
  for (const item of value) {
    if (typeof item !== "object" || item === null) return undefined;
    const time: LogArg = Reflect.get(item, "time");
    const level: LogArg = Reflect.get(item, "level");
    const scope: LogArg = Reflect.get(item, "scope");
    const message: LogArg = Reflect.get(item, "message");
    if (typeof time !== "number" || !isUiLogLevel(level) || typeof scope !== "string" || typeof message !== "string") {
      return undefined;
    }
    out.push({ time, level, scope, message });
  }
  return out;
}

export interface MobileLogEntry {
  readonly time: number;
  readonly level: UiLogLevel;
  readonly scope: string;
  readonly message: string;
}

export const MOBILE_LOGS_STORAGE_KEY = "vibevalley.mobile.logs.v1";
const MAX_MOBILE_LOG_ENTRIES = 200;
const ring: MobileLogEntry[] = [];
let installed = false;
let pendingFlush: Promise<void> | undefined;

function trimRing(): void {
  while (ring.length > MAX_MOBILE_LOG_ENTRIES) {
    ring.shift();
  }
}

function scheduleFlush(): void {
  if (pendingFlush !== undefined) return;
  pendingFlush = Promise.resolve().then(async () => {
    pendingFlush = undefined;
    try {
      await Storage.setItem(MOBILE_LOGS_STORAGE_KEY, JSON.stringify(ring));
    } catch {
      // Never throw from logging persistence.
    }
  });
}

export async function flushMobileLogs(): Promise<void> {
  if (pendingFlush !== undefined) {
    await pendingFlush;
  }
  try {
    await Storage.setItem(MOBILE_LOGS_STORAGE_KEY, JSON.stringify(ring));
  } catch {
    // Ignore storage errors in constrained/headless environments.
  }
}

export async function hydrateMobileLogs(): Promise<readonly MobileLogEntry[]> {
  try {
    const raw = await Storage.getItem(MOBILE_LOGS_STORAGE_KEY);
    if (raw === null || raw.trim() === "") return getMobileLogs();
    const parsed = parseMobileLogList(JSON.parse(raw));
    if (parsed === undefined) {
      await Storage.removeItem(MOBILE_LOGS_STORAGE_KEY);
      return getMobileLogs();
    }
    const merged = [...parsed, ...ring];
    ring.length = 0;
    for (const entry of merged.slice(-MAX_MOBILE_LOG_ENTRIES)) {
      ring.push(entry);
    }
  } catch {
    try {
      await Storage.removeItem(MOBILE_LOGS_STORAGE_KEY);
    } catch {
      // Ignore cleanup errors.
    }
  }
  return getMobileLogs();
}

export function getMobileLogs(): readonly MobileLogEntry[] {
  return [...ring];
}

export function exportMobileLogsText(): string {
  return ring.map((e) => `${new Date(e.time).toISOString()} [${e.level}] (${e.scope}) ${e.message}`).join("\n");
}

export async function clearMobileLogs(): Promise<void> {
  ring.length = 0;
  try {
    await Storage.removeItem(MOBILE_LOGS_STORAGE_KEY);
  } catch {
    // Ignore storage errors.
  }
}

export function logMobile(level: UiLogLevel, scope: string, message: string): void {
  ring.push({ time: Date.now(), level, scope, message });
  trimRing();
  scheduleFlush();
}

setLogSink((entry) => {
  const detail = entry.detail !== undefined ? ` ${formatLogArg(entry.detail)}` : "";
  logMobile(entry.level, entry.scope, `${entry.message}${detail}`);
});

export function installMobileLogger(): void {
  if (installed) return;
  installed = true;
  void hydrateMobileLogs();
  const origWarn = console.warn;
  const origError = console.error;
  setLogSink((entry) => {
    const detail = entry.detail !== undefined ? ` ${formatLogArg(entry.detail)}` : "";
    const text = `${entry.message}${detail}`;
    if (entry.level === "warn") origWarn.call(console, `[${entry.scope}] ${text}`);
    else if (entry.level === "error") origError.call(console, `[${entry.scope}] ${text}`);
    logMobile(entry.level, entry.scope, text);
  });
  console.warn = (...args: LogArg[]) => {
    origWarn.apply(console, args);
    logMobile("warn", "console", args.map(formatLogArg).join(" "));
  };
  console.error = (...args: LogArg[]) => {
    origError.apply(console, args);
    logMobile("error", "console", args.map(formatLogArg).join(" "));
  };
}

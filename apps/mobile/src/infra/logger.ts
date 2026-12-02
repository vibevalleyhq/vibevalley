import { Storage } from "nsh";
import { z } from "zod";

import { formatLogArg, type UiLogLevel } from "@vibevalley/protocol/ui";

const MobileLogEntrySchema = z.object({
  time: z.number(),
  level: z.enum(["debug", "info", "warn", "error"]),
  scope: z.string(),
  message: z.string(),
});

const MobileLogListSchema = z.array(MobileLogEntrySchema);

export interface MobileLogEntry {
  readonly time: number;
  readonly level: UiLogLevel;
  readonly scope: string;
  readonly message: string;
}

type LogArg = unknown;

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
    const parsed = MobileLogListSchema.safeParse(JSON.parse(raw));
    if (!parsed.success) {
      await Storage.removeItem(MOBILE_LOGS_STORAGE_KEY);
      return getMobileLogs();
    }
    const merged = [...parsed.data, ...ring];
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

export function reportIgnored(reason: string, err: LogArg): undefined {
  logMobile("debug", `ignored:${reason}`, formatLogArg(err));
  return undefined;
}

export function installMobileLogger(): void {
  if (installed) return;
  installed = true;
  void hydrateMobileLogs();
  const origWarn = console.warn;
  const origError = console.error;
  console.warn = (...args: LogArg[]) => {
    origWarn.apply(console, args);
    logMobile("warn", "console", args.map(formatLogArg).join(" "));
  };
  console.error = (...args: LogArg[]) => {
    origError.apply(console, args);
    logMobile("error", "console", args.map(formatLogArg).join(" "));
  };
}

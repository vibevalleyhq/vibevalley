export type MobileLogLevel = "debug" | "info" | "warn" | "error";

export interface MobileLogEntry {
  readonly time: number;
  readonly level: MobileLogLevel;
  readonly scope: string;
  readonly message: string;
}

type LogArg = Error | string | number | boolean | null | undefined | object;

const MAX_MOBILE_LOG_ENTRIES = 200;
const ring: MobileLogEntry[] = [];
let installed = false;

function formatArg(value: LogArg): string {
  if (value instanceof Error) {
    return value.stack ? `${value.name}: ${value.message}\n${value.stack}` : `${value.name}: ${value.message}`;
  }
  if (typeof value === "string") return value;
  try {
    return JSON.stringify(value) ?? String(value);
  } catch {
    return String(value);
  }
}

export function logMobile(level: MobileLogLevel, scope: string, message: string): void {
  if (ring.length >= MAX_MOBILE_LOG_ENTRIES) {
    ring.shift();
  }
  ring.push({ time: Date.now(), level, scope, message });
}

export function reportIgnored(reason: string, err: LogArg): undefined {
  logMobile("debug", `ignored:${reason}`, formatArg(err));
  return undefined;
}

export function recentMobileLogs(): readonly MobileLogEntry[] {
  return ring.slice();
}

export function formatMobileDiagnostics(): string {
  return ring.map((e) => `[${new Date(e.time).toISOString()}] ${e.level.toUpperCase()} ${e.scope}: ${e.message}`).join("\n");
}

export function installMobileLogger(): void {
  if (installed) return;
  installed = true;
  const origWarn = console.warn;
  const origError = console.error;
  console.warn = (...args: LogArg[]) => {
    origWarn.apply(console, args);
    logMobile("warn", "console", args.map(formatArg).join(" "));
  };
  console.error = (...args: LogArg[]) => {
    origError.apply(console, args);
    logMobile("error", "console", args.map(formatArg).join(" "));
  };
}

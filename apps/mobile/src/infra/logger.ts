import { formatLogArg, type UiLogLevel } from "@vibevalley/protocol/ui";

interface MobileLogEntry {
  readonly time: number;
  readonly level: UiLogLevel;
  readonly scope: string;
  readonly message: string;
}

type LogArg = unknown;

const MAX_MOBILE_LOG_ENTRIES = 200;
const ring: MobileLogEntry[] = [];
let installed = false;

export function logMobile(level: UiLogLevel, scope: string, message: string): void {
  if (ring.length >= MAX_MOBILE_LOG_ENTRIES) {
    ring.shift();
  }
  ring.push({ time: Date.now(), level, scope, message });
}

export function reportIgnored(reason: string, err: LogArg): undefined {
  logMobile("debug", `ignored:${reason}`, formatLogArg(err));
  return undefined;
}

export function installMobileLogger(): void {
  if (installed) return;
  installed = true;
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

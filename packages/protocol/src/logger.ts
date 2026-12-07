export type LogLevel = "debug" | "info" | "warn" | "error";
export type UiLogLevel = LogLevel;

export interface LogRecord {
  readonly level: LogLevel;
  readonly scope: string;
  readonly message: string;
  readonly detail?: unknown;
  readonly source: "logger" | "ignored";
  readonly time: number;
}

export type LogSink = (entry: LogRecord) => void;

export interface ScopedLogger {
  debug(message: string, detail?: unknown): void;
  info(message: string, detail?: unknown): void;
  warn(message: string, detail?: unknown): void;
  error(message: string, detail?: unknown): void;
}

/** Formats an arbitrary console or error argument for structured UI logging across desktop and mobile. */
export function formatLogArg(value: unknown): string {
  if (value instanceof Error) {
    return value.stack ? `${value.name}: ${value.message}\n${value.stack}` : `${value.name}: ${value.message}`;
  }
  if (typeof value === "string") return value;
  if (typeof value === "number" || typeof value === "boolean" || typeof value === "bigint" || typeof value === "symbol") {
    return String(value);
  }
  if (value === undefined) return "undefined";
  if (value === null) return "null";
  try {
    return JSON.stringify(value) ?? "[object]";
  } catch {
    return "[unserializable]";
  }
}

let activeSink: LogSink | null = null;

/** Registers the platform log sink (Mac IPC or Mobile ring buffer) and returns a restore handle. */
export function setLogSink(sink: LogSink | null): () => void {
  const prev = activeSink;
  activeSink = sink;
  return () => {
    if (activeSink === sink) activeSink = prev;
  };
}

function emitLog(level: LogLevel, scope: string, message: string, detail?: unknown, source: LogRecord["source"] = "logger"): void {
  const entry: LogRecord = {
    level,
    scope,
    message,
    ...(detail !== undefined ? { detail } : {}),
    source,
    time: Date.now(),
  };
  if (activeSink !== null) {
    try {
      activeSink(entry);
    } catch {
      // Never allow sink failures to disrupt application execution.
    }
    return;
  }
  if (level === "warn") {
    if (detail !== undefined) console.warn(`[${scope}] ${message}`, detail);
    else console.warn(`[${scope}] ${message}`);
  } else if (level === "error") {
    if (detail !== undefined) console.error(`[${scope}] ${message}`, detail);
    else console.error(`[${scope}] ${message}`);
  }
}

/** Creates a scoped structured logger routed through the active platform sink. */
export function createLogger(scope: string): ScopedLogger {
  return {
    debug: (message, detail) => emitLog("debug", scope, message, detail, "logger"),
    info: (message, detail) => emitLog("info", scope, message, detail, "logger"),
    warn: (message, detail) => emitLog("warn", scope, message, detail, "logger"),
    error: (message, detail) => emitLog("error", scope, message, detail, "logger"),
  };
}

/**
 * Explicit replacement for silent catch handlers:
 * records a debug-level diagnostic entry instead of dropping the failure silently.
 */
export function reportIgnored(reason: string, err: unknown): undefined {
  emitLog("debug", `ignored:${reason}`, formatLogArg(err), undefined, "ignored");
  return undefined;
}

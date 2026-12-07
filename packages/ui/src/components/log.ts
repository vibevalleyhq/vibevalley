export type UiLogLevel = "debug" | "info" | "warn" | "error";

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

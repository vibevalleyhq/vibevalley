export type JsonPrimitive = string | number | boolean | null;
export type JsonValue = JsonPrimitive | readonly JsonValue[] | { readonly [key: string]: JsonValue };
export type JsonValueObject = Readonly<Record<string, JsonValue>>;
export type JsonObject = Record<string, unknown>;

function toJsonValue(value: unknown): JsonValue | undefined {
  if (value === null || typeof value === "string" || typeof value === "boolean") return value;
  if (typeof value === "number") return Number.isFinite(value) ? value : null;
  if (Array.isArray(value)) {
    const arr: JsonValue[] = [];
    for (const item of value) {
      const converted = toJsonValue(item);
      if (converted !== undefined) arr.push(converted);
    }
    return arr;
  }
  if (typeof value === "object") {
    const out: Record<string, JsonValue> = {};
    for (const [k, v] of Object.entries(value)) {
      const converted = toJsonValue(v);
      if (converted !== undefined) out[k] = converted;
    }
    return out;
  }
  return undefined;
}

/** Parses `raw` as a JSON object with recursive `JsonValue` values (for `DesignJsonObject` state). */
export function parseJsonValueObject(raw: string | undefined): JsonValueObject {
  const obj = parseJsonObject(raw);
  if (!obj) return {};
  const out: Record<string, JsonValue> = {};
  for (const [k, v] of Object.entries(obj)) {
    const converted = toJsonValue(v);
    if (converted !== undefined) out[k] = converted;
  }
  return out;
}

/** Returns a shallow plain object copy when `value` is a non-null, non-array object. */
export function asJsonObject(value: unknown): JsonObject | undefined {
  if (typeof value !== "object" || value === null || Array.isArray(value)) return undefined;
  return Object.fromEntries(Object.entries(value));
}

/** Parses `raw` as a JSON object; returns `undefined` for blank, malformed, or non-object JSON. */
export function parseJsonObject(raw: string | undefined): JsonObject | undefined {
  if (!raw || raw.trim() === "") return undefined;
  try {
    return asJsonObject(JSON.parse(raw));
  } catch {
    return undefined;
  }
}

export function jsonStr(obj: JsonObject, key: string): string | undefined {
  const v = obj[key];
  return typeof v === "string" ? v : undefined;
}

export function jsonNum(obj: JsonObject, key: string): number | undefined {
  const v = obj[key];
  return typeof v === "number" && Number.isFinite(v) ? v : undefined;
}

export function jsonBool(obj: JsonObject, key: string): boolean | undefined {
  const v = obj[key];
  return typeof v === "boolean" ? v : undefined;
}

export function jsonArr(obj: JsonObject, key: string): readonly unknown[] | undefined {
  const v = obj[key];
  return Array.isArray(v) ? v : undefined;
}

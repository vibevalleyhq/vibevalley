export type DesignJsonRecord = Record<string, unknown>;

export function asDesignJsonObject(value: unknown): DesignJsonRecord | undefined {
  if (typeof value !== "object" || value === null || Array.isArray(value)) return undefined;
  return Object.fromEntries(Object.entries(value));
}

export function parseDesignJsonObject(raw: string | undefined): DesignJsonRecord | undefined {
  if (!raw || raw.trim() === "") return undefined;
  try {
    return asDesignJsonObject(JSON.parse(raw));
  } catch {
    return undefined;
  }
}

export function designJsonStr(obj: DesignJsonRecord, key: string): string | undefined {
  const v = obj[key];
  return typeof v === "string" ? v : undefined;
}

export function designJsonArr(obj: DesignJsonRecord, key: string): readonly unknown[] | undefined {
  const v = obj[key];
  return Array.isArray(v) ? v : undefined;
}

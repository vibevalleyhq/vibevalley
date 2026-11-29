import type { ChatTelemetry, EventTokens, SessionEvent, SessionEventType, ToolTarget } from "@vibevalley/protocol";

export type { ChatTelemetry, ToolTarget };

/** The steps kept for one session's log in the page. */
export const stepLimit = 240;

const TOOL_INPUT_PATH_KEYS = ["path", "file_path", "filePath", "TargetFile", "AbsolutePath", "file"] as const;
const TOOL_INPUT_LINE_KEYS = ["line", "start_line", "StartLine", "lineNumber", "offset"] as const;

export function parseJsonObject(raw: string | undefined): Record<string, unknown> | undefined {
  if (raw === undefined) return undefined;
  const trimmed = raw.trim();
  if (trimmed === "" || !trimmed.startsWith("{")) return undefined;
  try {
    const parsed: unknown = JSON.parse(trimmed);
    if (typeof parsed === "object" && parsed !== null && !Array.isArray(parsed)) {
      return Object.fromEntries(Object.entries(parsed));
    }
  } catch {
    // Non-JSON tool input falls back to raw text.
  }
  return undefined;
}

export function firstStringField(obj: Record<string, unknown>, keys: readonly string[]): string | undefined {
  for (const key of keys) {
    const val = obj[key];
    if (typeof val === "string") {
      const trimmed = val.trim();
      if (trimmed.length > 0) return trimmed;
    }
  }
  return undefined;
}

export function firstPositiveInt(obj: Record<string, unknown>, keys: readonly string[]): number | undefined {
  for (const key of keys) {
    const val = obj[key];
    if (typeof val === "number" && Number.isFinite(val) && val > 0) {
      return Math.floor(val);
    }
  }
  return undefined;
}

function isStrictlyAscending(events: readonly SessionEvent[]): boolean {
  for (let i = 1; i < events.length; i++) {
    if (events[i].seq <= events[i - 1].seq) return false;
  }
  return true;
}

function capTail(events: SessionEvent[], limit: number | null): SessionEvent[] {
  if (limit === null || events.length <= limit) return events;
  if (limit <= 0) return [];
  return events.slice(events.length - limit);
}

/**
 * Merges incoming steps by `(seq, revision)` in JS (matching `vibevalley_core::trajectory::merge_steps`),
 * fast-pathing O(1) append/tail-revision deltas without FFI JSON round-trips.
 */
export function mergeSteps(
  log: SessionEvent[],
  incoming: readonly SessionEvent[],
  options?: { readonly limit?: number | null; readonly replaceSameRevision?: boolean },
): SessionEvent[] {
  if (incoming.length === 0) return log;
  const limit = options?.limit === undefined ? stepLimit : options.limit;
  const replaceSameRevision = options?.replaceSameRevision ?? false;

  if (incoming.length === 1) {
    const s = incoming[0];
    if (log.length === 0) {
      return limit !== null && limit <= 0 ? [] : [s];
    }
    const last = log[log.length - 1];
    if (s.seq > last.seq) {
      if (limit !== null && log.length >= limit) {
        if (limit <= 0) return [];
        const next = log.slice(log.length - limit + 1);
        next.push(s);
        return next;
      }
      return [...log, s];
    }
    if (s.seq === last.seq) {
      const stale = replaceSameRevision ? s.revision < last.revision : s.revision <= last.revision;
      if (stale) return log;
      const next = limit !== null && log.length > limit ? log.slice(log.length - limit) : log.slice();
      if (next.length > 0) next[next.length - 1] = s;
      return next;
    }
  } else if (isStrictlyAscending(incoming)) {
    const lastSeq = log.length > 0 ? log[log.length - 1].seq : undefined;
    if (lastSeq === undefined) {
      return capTail(incoming.slice(), limit);
    }
    if (incoming[0].seq > lastSeq) {
      const total = log.length + incoming.length;
      if (limit !== null && total > limit) {
        if (limit <= 0) return [];
        const drop = total - limit;
        if (drop >= log.length) {
          return incoming.slice(drop - log.length);
        }
        return [...log.slice(drop), ...incoming];
      }
      return [...log, ...incoming];
    }
  }

  const bySeq = new Map<number, SessionEvent>();
  for (let i = 0; i < log.length; i++) {
    const item = log[i];
    bySeq.set(item.seq, item);
  }
  let changed = false;
  for (let i = 0; i < incoming.length; i++) {
    const s = incoming[i];
    const before = bySeq.get(s.seq);
    const shouldReplace = before === undefined || (replaceSameRevision ? s.revision >= before.revision : s.revision > before.revision);
    if (shouldReplace) {
      bySeq.set(s.seq, s);
      changed = true;
    }
  }
  if (!changed && (limit === null || log.length <= limit)) return log;
  const all = [...bySeq.values()].toSorted((a, b) => a.seq - b.seq);
  return capTail(all, limit);
}

function isDefaultHidden(type: SessionEventType): boolean {
  return type === "tool/result" || type === "run/start" || type === "run/end";
}

function isChatHidden(type: SessionEventType): boolean {
  return (
    type === "run/start" ||
    type === "tool/result" ||
    type === "permission/request" ||
    type === "permission/resolved" ||
    type === "interaction/request" ||
    type === "run/end"
  );
}

function filterShownEvents(log: readonly SessionEvent[], hidden: (type: SessionEventType) => boolean): SessionEvent[] {
  const results = new Map<number, SessionEvent>();
  for (const e of log) {
    if (e.type === "tool/result" && e.call !== undefined) {
      results.set(e.call, e);
    }
  }
  const out: SessionEvent[] = [];
  for (const e of log) {
    if (hidden(e.type)) continue;
    if (e.type === "tool/call") {
      const res = results.get(e.seq);
      if (res !== undefined) {
        const merged: SessionEvent = { ...e };
        if (res.output !== undefined) merged.output = res.output;
        if (res.ok !== undefined) merged.ok = res.ok;
        out.push(merged);
        continue;
      }
    }
    out.push(e);
  }
  return out;
}

/** Folds `tool/result` onto its matching `tool/call` and drops run/result wrappers (matching `vibevalley_core::trajectory::shown_events`). */
export function shownEvents(log: readonly SessionEvent[]): SessionEvent[] {
  return filterShownEvents(log, isDefaultHidden);
}

/** Folds `tool/result` onto its matching `tool/call` and drops non-chat lifecycle/prompt wrappers (matching `vibevalley_core::trajectory::visible_chat_steps`). */
export function visibleChatSteps(steps: readonly SessionEvent[]): SessionEvent[] {
  return filterShownEvents(steps, isChatHidden);
}

/** Extracts the target file path, line number, and diff capability from a tool step (matching `vibevalley_core::trajectory::extract_tool_target`). */
export function extractToolTarget(step: Pick<SessionEvent, "action" | "tool" | "input" | "text">): ToolTarget | undefined {
  let foundPath: string | undefined;
  let foundLine: number | undefined;

  const obj = parseJsonObject(step.input);
  if (obj !== undefined) {
    foundPath = firstStringField(obj, TOOL_INPUT_PATH_KEYS);
    foundLine = firstPositiveInt(obj, TOOL_INPUT_LINE_KEYS);
  }

  if (foundPath === undefined && (step.action === "read_file" || step.action === "edit_file")) {
    const token = step.text.trim().split(/\s+/u)[0];
    if (token !== undefined && (token.includes("/") || token.includes("."))) {
      const colonIdx = token.indexOf(":");
      const rawPath = colonIdx >= 0 ? token.slice(0, colonIdx) : token;
      if (rawPath.length > 0) foundPath = rawPath;
      if (colonIdx >= 0) {
        const parsedLine = Number(token.slice(colonIdx + 1));
        if (Number.isFinite(parsedLine) && parsedLine > 0) {
          foundLine = Math.floor(parsedLine);
        }
      }
    }
  }

  if (foundPath === undefined) return undefined;
  const toolLower = (step.tool ?? "").toLowerCase();
  const canDiff =
    step.action === "edit_file" || toolLower.includes("edit") || toolLower.includes("write") || toolLower.includes("replace") || toolLower.includes("patch");

  return foundLine !== undefined ? { path: foundPath, line: foundLine, canDiff } : { path: foundPath, canDiff };
}

/** Aggregates token usage, context fill, turns, and tool counts across a session's steps (matching `vibevalley_core::trajectory::compute_telemetry`). */
export function computeTelemetry(steps: readonly SessionEvent[], latestTokens?: EventTokens, defaultWindow = 200_000): ChatTelemetry {
  let cachedRead = 0;
  let totalInput = 0;
  let output = 0;
  let reasoning = 0;
  let contextUsed = 0;
  let contextWindow = defaultWindow;
  let turns = 0;
  let toolCount = 0;
  let hasData = false;

  const fold = (tok: EventTokens): void => {
    cachedRead += Math.max(0, tok.cacheRead);
    const stepTotalIn = Math.max(tok.input, tok.cacheRead);
    totalInput += stepTotalIn;
    output += Math.max(0, tok.output);
    reasoning += Math.max(0, tok.reasoning ?? 0);
    contextUsed = tok.contextUsed !== undefined && tok.contextUsed > 0 ? tok.contextUsed : stepTotalIn;
    if (tok.contextWindow !== undefined && tok.contextWindow > 0) {
      contextWindow = tok.contextWindow;
    }
  };

  for (const step of steps) {
    if (step.type === "user/message" && step.under === undefined) turns += 1;
    if (step.type === "tool/call") toolCount += 1;
    if (step.tokens !== undefined) {
      hasData = true;
      fold(step.tokens);
    }
  }

  if (!hasData) {
    if (latestTokens !== undefined) {
      hasData = true;
      fold(latestTokens);
    }
  } else if (latestTokens !== undefined) {
    if (latestTokens.contextUsed !== undefined && latestTokens.contextUsed > 0) {
      contextUsed = latestTokens.contextUsed;
    }
    if (latestTokens.contextWindow !== undefined && latestTokens.contextWindow > 0) {
      contextWindow = latestTokens.contextWindow;
    }
  }

  const uncachedInput = Math.max(0, totalInput - cachedRead);
  const effectiveWindow = Math.max(1, contextWindow);
  const contextPct = Math.min(100, Math.round((contextUsed / effectiveWindow) * 100));
  const cacheHitPct = totalInput > 0 ? Math.min(100, Math.round((cachedRead / totalInput) * 100)) : 0;

  return {
    cachedRead,
    uncachedInput,
    totalInput,
    output,
    reasoning,
    contextUsed,
    contextWindow: effectiveWindow,
    contextPct,
    cacheHitPct,
    turns,
    toolCount,
    hasData,
  };
}

/** Formats a token count compactly (e.g. `62.4k`, `1M`). */
export function formatTokens(n: number): string {
  if (n >= 1_000_000) return `${(n / 1_000_000).toFixed(1).replace(/\.0$/u, "")}M`;
  if (n >= 1_000) return `${(n / 1_000).toFixed(1).replace(/\.0$/u, "")}k`;
  return String(Math.round(n));
}

import { t } from "@vibevalley/i18n";
import type { HostTreeItem, SessionEvent } from "@vibevalley/protocol";

export type ChatErrorKind = "network" | "model" | "rate_limit" | "quota" | "other";

export function classifyChatError(text: string): ChatErrorKind {
  const lower = text.toLowerCase();
  if (/(429|rate[_ -]?limit|too many requests|throttl)/u.test(lower)) return "rate_limit";
  if (/(quota|credit|balance|billing|insufficient|exceeded your current|usage limit)/u.test(lower)) return "quota";
  if (/(network|timeout|timed out|econn|enotfound|socket|connection|fetch failed|offline|dns|504)/u.test(lower)) return "network";
  if (/(model|context length|max tokens|overloaded|503|502|invalid_request|unsupported)/u.test(lower)) return "model";
  return "other";
}

export function errorCategoryLabel(kind: ChatErrorKind): string {
  switch (kind) {
    case "network":
      return t("web.shell.chat.errorCategoryNetwork");
    case "model":
      return t("web.shell.chat.errorCategoryModel");
    case "rate_limit":
      return t("web.shell.chat.errorCategoryRateLimit");
    case "quota":
      return t("web.shell.chat.errorCategoryQuota");
    case "other":
      return t("web.shell.chat.errorCategoryUnknown");
  }
}

/** Extracts retry delay in seconds from server retry notices (e.g. "retry in 12s", "after 30 seconds"). */
export function parseRetryAfterSeconds(text: string): number | undefined {
  const match = /(?:retry(?:\s+after|\s+in)?|wait|after)\s+(\d+)\s*(?:s|sec|secs|second|seconds)\b/iu.exec(text) ?? /\b(\d+)\s*s\b/iu.exec(text);
  if (!match?.[1]) return undefined;
  const secs = Number.parseInt(match[1], 10);
  return Number.isFinite(secs) && secs > 0 ? secs : undefined;
}

export function formatMessageTime(ms: number): string {
  if (!Number.isFinite(ms) || ms <= 0) return "";
  const d = new Date(ms);
  const hh = String(d.getHours()).padStart(2, "0");
  const mm = String(d.getMinutes()).padStart(2, "0");
  return `${hh}:${mm}`;
}

/** Returns the active `@query` token at the end of the draft, or undefined if not typing a file mention. */
export function mentionQuery(draft: string): string | undefined {
  const match = /(?:^|\s)@([^\s@]*)$/u.exec(draft);
  return match ? match[1] : undefined;
}

export function applyMention(draft: string, path: string): string {
  return draft.replace(/(^|\s)@([^\s@]*)$/u, `$1@${path} `);
}

export interface MentionFileItem {
  readonly path: string;
  readonly name: string;
}

export function flattenTreeFiles(items: readonly HostTreeItem[], out: MentionFileItem[] = []): MentionFileItem[] {
  for (const item of items) {
    if (item.children !== undefined && item.children.length > 0) {
      flattenTreeFiles(item.children, out);
    } else if (item.disabled !== true) {
      out.push({ path: item.id, name: item.label });
    }
  }
  return out;
}

export function filterMentionFiles(files: readonly MentionFileItem[], query: string, limit = 8): readonly MentionFileItem[] {
  const q = query.trim().toLowerCase();
  const matched = q.length === 0 ? files : files.filter((f) => f.path.toLowerCase().includes(q) || f.name.toLowerCase().includes(q));
  return matched.slice(0, limit);
}

const DRAFT_PREFIX = "vv.chat.draft:";

export function draftStorageKey(sessionId: string, tabId: number): string {
  return sessionId ? `${DRAFT_PREFIX}session:${sessionId}` : `${DRAFT_PREFIX}tab:${tabId}`;
}

export function loadChatDraft(key: string): string {
  try {
    return globalThis.localStorage?.getItem(key) ?? "";
  } catch {
    return "";
  }
}

export function saveChatDraft(key: string, value: string): void {
  try {
    if (value.length === 0) globalThis.localStorage?.removeItem(key);
    else globalThis.localStorage?.setItem(key, value);
  } catch {
    // Ignore storage errors in restricted environments.
  }
}

export function clearChatDraft(key: string): void {
  try {
    globalThis.localStorage?.removeItem(key);
  } catch {
    // Ignore storage errors.
  }
}

/** Identifies tool calls that failed due to user permission denial. */
export function computeDeniedToolSeqs(steps: readonly SessionEvent[]): ReadonlySet<number> {
  const denied = new Set<number>();
  const deniedTools = new Set<string>();
  for (const step of steps) {
    if (step.type === "permission/resolved" && step.ok === false) {
      if (step.call !== undefined) denied.add(step.call);
      if (step.tool !== undefined) deniedTools.add(step.tool);
      if (step.permission?.tool !== undefined) deniedTools.add(step.permission.tool);
    } else if (step.type === "tool/call" && step.ok === false) {
      const toolName = step.tool ?? "";
      const outLower = (step.output ?? step.text).toLowerCase();
      if (deniedTools.has(toolName)) {
        denied.add(step.seq);
        deniedTools.delete(toolName);
      } else if (/(permission denied|user denied|denied by user)/u.test(outLower)) {
        denied.add(step.seq);
      }
    }
  }
  return denied;
}

/** Computes turn duration (ms) from each user message / run start to its concluding llm/usage or run/end step. */
export function computeTurnDurations(steps: readonly SessionEvent[]): ReadonlyMap<number, number> {
  const durations = new Map<number, number>();
  let turnStart: number | undefined;
  for (const step of steps) {
    if (step.type === "user/message" || (step.type === "run/start" && turnStart === undefined)) {
      turnStart = step.time;
    } else if ((step.type === "llm/usage" || step.type === "run/end") && turnStart !== undefined) {
      const elapsed = Math.max(0, step.time - turnStart);
      durations.set(step.seq, elapsed);
      if (step.type === "run/end") turnStart = undefined;
    }
  }
  return durations;
}

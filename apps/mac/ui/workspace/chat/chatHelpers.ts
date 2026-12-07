import { t } from "@vibevalley/i18n";
import type { HostTreeItem, Issue, Note, PhaseView, SessionEvent } from "@vibevalley/protocol";

import { parseJsonSafe } from "../../infra/base/json";
import type { ChatPhase } from "../chatSession";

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

export type MentionFileBadge = "active" | "open" | "modified";

export interface MentionFileItem {
  readonly path: string;
  readonly name: string;
  readonly badge?: MentionFileBadge | undefined;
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

const BADGE_RANK: Record<MentionFileBadge, number> = {
  active: 0,
  open: 1,
  modified: 2,
};

/**
 * Ranks workspace files for `@` mentions so files open in the adjacent/active split tabs appear first,
 * followed by other open tabs, then git-modified files, then the rest of the workspace tree.
 */
export function prioritizeMentionFiles(
  treeFiles: readonly MentionFileItem[],
  opts: {
    readonly openTabs?: readonly { readonly title: string; readonly active: boolean; readonly kind: string }[] | undefined;
    readonly gitFiles?: readonly string[] | undefined;
  },
): readonly MentionFileItem[] {
  const activeTitles = new Set<string>();
  const openTitles = new Set<string>();
  for (const tab of opts.openTabs ?? []) {
    const k = tab.kind.toLowerCase();
    if (k === "chat" || k === "terminal") continue;
    const title = tab.title.trim();
    if (!title) continue;
    if (tab.active) activeTitles.add(title);
    else openTitles.add(title);
  }
  const modifiedPaths = new Set<string>(opts.gitFiles ?? []);

  const byPath = new Map<string, MentionFileItem>();
  for (const f of treeFiles) {
    let badge: MentionFileBadge | undefined;
    if (activeTitles.has(f.name) || activeTitles.has(f.path)) badge = "active";
    else if (openTitles.has(f.name) || openTitles.has(f.path)) badge = "open";
    else if (modifiedPaths.has(f.path)) badge = "modified";
    byPath.set(f.path, badge !== undefined ? { ...f, badge } : f);
  }
  // Ensure modified files not yet in the flattened tree (e.g. collapsed folders) still appear in `@`.
  for (const path of modifiedPaths) {
    if (byPath.has(path)) continue;
    const name = path.split("/").at(-1) ?? path;
    const badge: MentionFileBadge =
      activeTitles.has(name) || activeTitles.has(path) ? "active" : openTitles.has(name) || openTitles.has(path) ? "open" : "modified";
    byPath.set(path, { path, name, badge });
  }
  return [...byPath.values()].toSorted((a, b) => {
    const ra = a.badge !== undefined ? BADGE_RANK[a.badge] : 3;
    const rb = b.badge !== undefined ? BADGE_RANK[b.badge] : 3;
    return ra - rb;
  });
}

export function filterMentionFiles(files: readonly MentionFileItem[], query: string, limit = 8): readonly MentionFileItem[] {
  const q = query.trim().toLowerCase();
  const matched = q.length === 0 ? files : files.filter((f) => f.path.toLowerCase().includes(q) || f.name.toLowerCase().includes(q));
  return matched.slice(0, limit);
}

/** Returns the active `#query` token at the end of the draft, or undefined if not typing an issue/note reference. */
export function hashQuery(draft: string): string | undefined {
  const match = /(?:^|\s)#([^\s#]*)$/u.exec(draft);
  return match ? match[1] : undefined;
}

export function applyHashReference(draft: string, token: string): string {
  return draft.replace(/(^|\s)#([^\s#]*)$/u, `$1${token} `);
}

export interface HashRefItem {
  readonly key: string;
  readonly kind: "issue" | "note";
  readonly token: string;
  readonly title: string;
  readonly subtitle?: string | undefined;
}

export function filterHashRefs(items: readonly HashRefItem[], query: string, limit = 8): readonly HashRefItem[] {
  const q = query.trim().toLowerCase();
  const matched =
    q.length === 0
      ? items
      : items.filter(
          (item) => item.token.toLowerCase().includes(q) || item.title.toLowerCase().includes(q) || (item.subtitle?.toLowerCase().includes(q) ?? false),
        );
  return matched.slice(0, limit);
}

export type DraftInlinePart =
  | { readonly key: string; readonly kind: "skill"; readonly token: string; readonly label: string }
  | { readonly key: string; readonly kind: "file"; readonly token: string; readonly label: string; readonly path: string; readonly isImage: boolean }
  | { readonly key: string; readonly kind: "issue"; readonly token: string; readonly label: string }
  | { readonly key: string; readonly kind: "note"; readonly token: string; readonly label: string };

const IMAGE_EXT_RE = /\.(?:png|jpe?g|gif|webp|svg|avif|bmp|ico)$/iu;

/**
 * Extracts structured inline tokens from the composer draft (`/skill`, `@file`, `#123`, `[[note]]`)
 * so the composer and feed can render them as rich color-coded Part pills.
 */
export function extractDraftParts(draft: string): readonly DraftInlinePart[] {
  const parts: DraftInlinePart[] = [];
  const seen = new Set<string>();
  const skillMatch = /^\/([a-zA-Z0-9._:-]+)(?=\s|$)/u.exec(draft);
  if (skillMatch?.[1]) {
    const token = `/${skillMatch[1]}`;
    seen.add(`skill:${token}`);
    parts.push({ key: `skill:${token}`, kind: "skill", token, label: token });
  }
  const mentionRe = /(?:^|\s)@([^\s@]+)(?=\s|$)/gu;
  for (const m of draft.matchAll(mentionRe)) {
    const path = m[1];
    if (!path) continue;
    const key = `file:${path}`;
    if (seen.has(key)) continue;
    seen.add(key);
    const label = path.split("/").at(-1) ?? path;
    parts.push({ key, kind: "file", token: `@${path}`, label, path, isImage: IMAGE_EXT_RE.test(label) });
  }
  const issueRe = /(?:^|\s)(#\d+)(?=\s|$)/gu;
  for (const m of draft.matchAll(issueRe)) {
    const tag = m[1];
    if (!tag) continue;
    const key = `issue:${tag}`;
    if (seen.has(key)) continue;
    seen.add(key);
    parts.push({ key, kind: "issue", token: tag, label: tag });
  }
  const noteRe = /\[\[([^[\]]+)\]\]/gu;
  for (const m of draft.matchAll(noteRe)) {
    const raw = m[1]?.trim();
    if (!raw) continue;
    const token = `[[${m[1]}]]`;
    const noteMatch = /^note:([^|]+)\|(.+)$/u.exec(raw);
    const label = noteMatch?.[2]?.trim() || raw;
    const key = noteMatch?.[1] ? `note:${noteMatch[1].trim()}` : `note:${label}`;
    if (seen.has(key)) continue;
    seen.add(key);
    parts.push({ key, kind: "note", token, label });
  }
  return parts;
}

export function removeDraftPart(draft: string, token: string): string {
  const escaped = token.replace(/[.*+?^${}()|[\]\\]/gu, "\\$&");
  return draft
    .replace(new RegExp(`(^|\\s)${escaped}(?=\\s|$)`, "u"), "$1")
    .replace(/[ \t]{2,}/gu, " ")
    .trimStart();
}

const DRAFT_PREFIX = "vv.chat.draft:";

export function draftStorageKey(sessionId: string, tabId: number, scope?: string): string {
  if (sessionId) return `${DRAFT_PREFIX}session:${sessionId}`;
  const cleanScope = scope?.replace(/\/+$/u, "") ?? "";
  return cleanScope ? `${DRAFT_PREFIX}tab:${cleanScope}:${tabId}` : `${DRAFT_PREFIX}tab:${tabId}`;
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

export function phaseFromSessionTag(tag: PhaseView["_tag"]): ChatPhase {
  switch (tag) {
    case "working":
      return "working";
    case "failed":
      return "error";
    case "done":
    case "resting":
    case "closed":
      return "ready";
  }
}

export function buildHashRefItems(issues: readonly Issue[], notes: readonly Note[]): HashRefItem[] {
  const items: HashRefItem[] = [];
  for (const issue of issues) {
    items.push({ key: `issue:${issue.id}`, kind: "issue", token: `#${issue.number}`, title: issue.title, subtitle: issue.status });
  }
  for (const note of notes) {
    items.push({ key: `note:${note.id}`, kind: "note", token: `[[note:${note.id}|${note.title}]]`, title: note.title, subtitle: note.noteType });
  }
  return items;
}

/** Parses `file:///path/to/file.ts:42` or `file:///path/to/file.ts#L42-L50` into `{ path, line }`. */
export function parseFileLineUrl(url: string): { readonly path: string; readonly line?: number | undefined } {
  const raw = url.startsWith("file://") ? url.slice("file://".length) : url;
  let decoded = raw;
  try {
    decoded = decodeURI(raw);
  } catch {
    // Keep raw path when percent-encoding is malformed.
  }
  const hashLine = /^(.+?)#L(\d+)(?:-L?\d+)?$/iu.exec(decoded);
  if (hashLine?.[1] && hashLine[2]) {
    const line = Number.parseInt(hashLine[2], 10);
    return { path: hashLine[1], ...(line > 0 ? { line } : {}) };
  }
  const colonLine = /^(.+?):(\d+)(?::\d+)?$/u.exec(decoded);
  if (colonLine?.[1] && colonLine[2]) {
    const line = Number.parseInt(colonLine[2], 10);
    return { path: colonLine[1], ...(line > 0 ? { line } : {}) };
  }
  return { path: decoded };
}

const DESTRUCTIVE_PERMISSION_RE =
  /(?:\brm\s+-[a-z]*r[a-z]*f|\brm\s+-rf\b|\bgit\s+push\s+(?:--force|-f\b|--force-with-lease)|\bgit\s+reset\s+--hard\b|\bgit\s+clean\s+-[a-z]*f|\bsudo\b|\bmkfs\b|\bdd\s+if=|\bchmod\s+-R\s+777\b|\bdrop\s+(?:table|database)\b|\btruncate\s+table\b|\bkillall\b|\bshutdown\b|\breboot\b)/iu;

/** Flags high-risk destructive shell/tool permission requests so the card renders explicit risk affordances. */
export function classifyPermissionRisk(tool: string, summary?: string | null, input?: string | null): "high" | "normal" {
  const combined = `${tool} ${summary ?? ""} ${input ?? ""}`;
  return DESTRUCTIVE_PERMISSION_RE.test(combined) ? "high" : "normal";
}

/** Partitions pending permission requests into safe-to-batch-approve items and risky/plan items that require individual review. */
export function partitionBatchPermissions<
  T extends { readonly tool: string; readonly summary?: string | null | undefined; readonly input?: string | null | undefined; readonly plan?: unknown },
>(permissions: readonly T[]): { readonly safe: readonly T[]; readonly risky: readonly T[] } {
  const safe: T[] = [];
  const risky: T[] = [];
  for (const perm of permissions) {
    if (perm.plan === undefined && classifyPermissionRisk(perm.tool, perm.summary, perm.input) === "normal") {
      safe.push(perm);
    } else {
      risky.push(perm);
    }
  }
  return { safe, risky };
}

/** Formats a concise human-readable scope rule for `allowAlways` permission grants. */
export function formatPermissionScope(tool: string, summary?: string | null, input?: string | null): string {
  const trimmedSummary = summary?.trim() ?? "";
  if (trimmedSummary.length > 0) {
    const firstLine = trimmedSummary.split("\n")[0]?.trim() ?? trimmedSummary;
    const clipped = firstLine.length > 48 ? `${firstLine.slice(0, 47)}…` : firstLine;
    return `${tool} (${clipped})`;
  }
  if (input !== undefined && input !== null && input.length > 0) {
    const res = parseJsonSafe(input);
    const parsed = res.ok ? res.value : null;
    if (parsed !== null && typeof parsed === "object" && !Array.isArray(parsed)) {
      const entries = new Map<string, unknown>(Object.entries(parsed));
      const target: unknown = entries.get("command") ?? entries.get("CommandLine") ?? entries.get("path") ?? entries.get("file_path") ?? entries.get("Path");
      if (typeof target === "string" && target.trim().length > 0) {
        const text = target.trim();
        const clipped = text.length > 48 ? `${text.slice(0, 47)}…` : text;
        return `${tool} (${clipped})`;
      }
    }
  }
  return tool;
}

/** Whether a failed tool call with a specialized preview (edit/web/todo) must also show its raw error output box. */
export function shouldRenderPreviewFailureOutput(failed: boolean, hasSpecializedPreviewWithoutOutput: boolean, output: string | undefined): boolean {
  return failed && hasSpecializedPreviewWithoutOutput && Boolean(output && output.trim().length > 0);
}

import { computed } from "nsh";

import type { HostRailFrame, Issue, SessionView } from "@vibevalley/protocol";

import { frame } from "../../../infra/bridge";
import { useSessionsSlice } from "../../../infra/frame";

export interface LiveIssueWorker {
  readonly key: string;
  readonly agent?: string | undefined;
  readonly runtime?: string | undefined;
  readonly sessionId?: string | undefined;
  readonly label: string;
  readonly source: "chat" | "terminal";
}

function isAsciiAlnum(ch: string | undefined): boolean {
  if (!ch) return false;
  const code = ch.charCodeAt(0);
  return (code >= 48 && code <= 57) || (code >= 65 && code <= 90) || (code >= 97 && code <= 122);
}

function isAsciiDigit(ch: string | undefined): boolean {
  if (!ch) return false;
  const code = ch.charCodeAt(0);
  return code >= 48 && code <= 57;
}

/** Extracts the first positive `#<number>` issue tag from free text (chat brief, terminal title). */
function parseHashIssueTag(text: string | undefined): number | undefined {
  if (!text) return undefined;
  for (let i = 0; i < text.length; i += 1) {
    if (text[i] !== "#") continue;
    const prev = i > 0 ? text[i - 1] : undefined;
    if (isAsciiAlnum(prev) || prev === "_" || prev === "#" || prev === "&") continue;
    let end = i + 1;
    while (end < text.length && isAsciiDigit(text[end])) end += 1;
    if (end <= i + 1) continue;
    const next = end < text.length ? text[end] : undefined;
    if (isAsciiAlnum(next) || next === "_") continue;
    const n = Number.parseInt(text.slice(i + 1, end), 10);
    if (Number.isSafeInteger(n) && n > 0) return n;
  }
  return undefined;
}

function leadingPositiveNumber(segment: string): number | undefined {
  let end = 0;
  while (end < segment.length && isAsciiDigit(segment[end])) end += 1;
  if (end === 0) return undefined;
  if (end < segment.length) {
    const next = segment[end];
    if (next !== "-" && next !== "_" && next !== "." && next !== "/") return undefined;
  }
  const n = Number.parseInt(segment.slice(0, end), 10);
  return Number.isSafeInteger(n) && n > 0 ? n : undefined;
}

/** Extracts a positive issue tag from a git branch or worktree path (e.g. `issue-362`, `feat/362-fix`, `i362`, `#362`). */
function parseBranchIssueTag(raw: string | undefined): number | undefined {
  if (!raw) return undefined;
  const fromHash = parseHashIssueTag(raw);
  if (fromHash !== undefined) return fromHash;
  const lower = raw.toLowerCase();
  for (const segment of lower.split("/")) {
    if (!segment) continue;
    for (const prefix of ["issue-", "issue_", "issues-", "issues_", "gh-", "vv-"]) {
      if (segment.startsWith(prefix)) {
        const n = leadingPositiveNumber(segment.slice(prefix.length));
        if (n !== undefined) return n;
      }
    }
    if (segment.startsWith("i") && isAsciiDigit(segment[1])) {
      const n = leadingPositiveNumber(segment.slice(1));
      if (n !== undefined) return n;
    }
    const n = leadingPositiveNumber(segment);
    if (n !== undefined) return n;
  }
  return undefined;
}

function normalizePath(p: string | undefined): string {
  if (!p) return "";
  return p.endsWith("/") && p.length > 1 ? p.slice(0, -1) : p;
}

interface LiveIssueWorkersIndex {
  readonly byIssueId: ReadonlyMap<string, readonly LiveIssueWorker[]>;
  readonly byIssueNumber: ReadonlyMap<number, readonly LiveIssueWorker[]>;
}

const EMPTY_WORKERS: readonly LiveIssueWorker[] = Object.freeze([]);
let cachedSessionsRef: readonly SessionView[] | undefined;
let cachedRailRef: HostRailFrame | undefined;
let cachedIndex: LiveIssueWorkersIndex = { byIssueId: new Map(), byIssueNumber: new Map() };

function pushUnique<K>(map: Map<K, LiveIssueWorker[]>, key: K, worker: LiveIssueWorker): void {
  let list = map.get(key);
  if (!list) {
    list = [worker];
    map.set(key, list);
    return;
  }
  if (!list.some((w) => w.key === worker.key)) list.push(worker);
}

/** Builds a single O(S + P*T) index across all live sessions and terminal tabs once per slice/rail tick. */
function liveIssueWorkersIndex(sessions: readonly SessionView[], rail: HostRailFrame | undefined): LiveIssueWorkersIndex {
  if (sessions === cachedSessionsRef && rail === cachedRailRef) return cachedIndex;
  const byIssueId = new Map<string, LiveIssueWorker[]>();
  const byIssueNumber = new Map<number, LiveIssueWorker[]>();
  const branchByPath = new Map<string, string>();
  for (const p of rail?.projects ?? []) {
    if (p.branch) branchByPath.set(normalizePath(p.path), p.branch);
    for (const w of p.worktrees ?? []) {
      if (w.branch) branchByPath.set(normalizePath(w.path), w.branch);
    }
  }

  for (const s of sessions) {
    if (s.phase._tag !== "working" || s.controller !== "user") continue;
    const worker: LiveIssueWorker = {
      key: `chat:${s.profile ?? s.runtime}`,
      agent: s.profile,
      runtime: s.runtime,
      sessionId: s.id,
      label: s.name || s.runtime,
      source: "chat",
    };
    if (s.issue) pushUnique(byIssueId, s.issue, worker);
    const cwdNorm = normalizePath(s.cwd);
    const branch = cwdNorm ? branchByPath.get(cwdNorm) : undefined;
    const tags = new Set<number>();
    const t1 = parseHashIssueTag(s.brief);
    const t2 = parseHashIssueTag(s.name);
    const t3 = parseBranchIssueTag(branch);
    const t4 = parseBranchIssueTag(s.cwd);
    if (t1 !== undefined) tags.add(t1);
    if (t2 !== undefined) tags.add(t2);
    if (t3 !== undefined) tags.add(t3);
    if (t4 !== undefined) tags.add(t4);
    for (const n of tags) pushUnique(byIssueNumber, n, worker);
  }

  for (const p of rail?.projects ?? []) {
    const projectIssue = parseBranchIssueTag(p.branch) ?? parseBranchIssueTag(p.path);
    for (const tab of p.tabs ?? []) {
      if (tab.kind !== "terminal") continue;
      const working = tab.runningState === "working" || tab.running === true;
      if (!working || !tab.runningAgent) continue;
      const tabIssue = parseHashIssueTag(tab.title) ?? parseBranchIssueTag(tab.title) ?? projectIssue;
      if (tabIssue === undefined) continue;
      pushUnique(byIssueNumber, tabIssue, {
        key: `terminal:${tab.runningAgent}`,
        runtime: tab.runningAgent,
        label: tab.runningLabel ?? tab.runningAgent,
        source: "terminal",
      });
    }
  }

  cachedSessionsRef = sessions;
  cachedRailRef = rail;
  cachedIndex = { byIssueId, byIssueNumber };
  return cachedIndex;
}

/** O(1) per-card lookup into the shared live-worker index (replaces O(N * (S + P * T)) per-card scans). */
function liveIssueWorkersFor(
  issue: Pick<Issue, "id" | "number">,
  sessions: readonly SessionView[],
  rail: HostRailFrame | undefined,
): readonly LiveIssueWorker[] {
  const index = liveIssueWorkersIndex(sessions, rail);
  const byId = index.byIssueId.get(issue.id);
  const byNum = index.byIssueNumber.get(issue.number);
  if (!byId && !byNum) return EMPTY_WORKERS;
  if (!byId) return byNum ?? EMPTY_WORKERS;
  if (!byNum) return byId;
  const out = [...byId];
  for (const w of byNum) {
    if (!out.some((x) => x.key === w.key)) out.push(w);
  }
  return out;
}

export function useLiveIssueWorkers(issue: () => Pick<Issue, "id" | "number">): () => readonly LiveIssueWorker[] {
  const sessions = useSessionsSlice();
  const rail = frame("rail");
  return computed(() => liveIssueWorkersFor(issue(), sessions()?.sessions ?? [], rail() ?? undefined));
}

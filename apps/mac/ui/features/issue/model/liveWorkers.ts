import { computed } from "nsh";

import type { HostRailFrame, Issue, SessionView } from "@vibevalley/protocol";

import { frame } from "../../../infra/bridge";
import { useSessionsSlice } from "../../../infra/frame";

export interface LiveIssueWorker {
  readonly key: string;
  readonly agent?: string | undefined;
  readonly runtime?: string | undefined;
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

/** Extracts the first positive `#<number>` issue reference from free text (chat brief, terminal title). */
export function extractIssueNumberFromText(text: string | undefined): number | undefined {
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

/** Extracts a positive issue number from a git branch or worktree path (e.g. `issue-362`, `feat/362-fix`, `i362`, `#362`). */
export function extractIssueNumberFromBranch(raw: string | undefined): number | undefined {
  if (!raw) return undefined;
  const fromHash = extractIssueNumberFromText(raw);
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

/** Merges real-time working Workspace Chat sessions and local coding-agent terminal tabs matching `issue`. */
export function liveIssueWorkersFor(issue: Pick<Issue, "id" | "number">, sessions: readonly SessionView[], rail: HostRailFrame | undefined): LiveIssueWorker[] {
  const out: LiveIssueWorker[] = [];
  const seen = new Set<string>();
  const branchByPath = new Map<string, string>();
  for (const p of rail?.projects ?? []) {
    if (p.branch) branchByPath.set(normalizePath(p.path), p.branch);
    for (const w of p.worktrees ?? []) {
      if (w.branch) branchByPath.set(normalizePath(w.path), w.branch);
    }
  }

  for (const s of sessions) {
    if (s.phase._tag !== "working" || s.controller !== "user") continue;
    const cwdNorm = normalizePath(s.cwd);
    const branch = cwdNorm ? branchByPath.get(cwdNorm) : undefined;
    const matched =
      s.issue === issue.id ||
      extractIssueNumberFromText(s.brief) === issue.number ||
      extractIssueNumberFromText(s.name) === issue.number ||
      extractIssueNumberFromBranch(branch) === issue.number ||
      extractIssueNumberFromBranch(s.cwd) === issue.number;
    if (!matched) continue;
    const dedupe = `chat:${s.profile ?? s.runtime}`;
    if (seen.has(dedupe)) continue;
    seen.add(dedupe);
    out.push({
      key: dedupe,
      agent: s.profile,
      runtime: s.runtime,
      label: s.name || s.runtime,
      source: "chat",
    });
  }

  for (const p of rail?.projects ?? []) {
    const projectIssue = extractIssueNumberFromBranch(p.branch) ?? extractIssueNumberFromBranch(p.path);
    for (const tab of p.tabs ?? []) {
      if (tab.kind !== "terminal") continue;
      const working = tab.runningState === "working" || tab.running === true;
      if (!working || !tab.runningAgent) continue;
      const tabIssue = extractIssueNumberFromText(tab.title) ?? extractIssueNumberFromBranch(tab.title) ?? projectIssue;
      if (tabIssue !== issue.number) continue;
      const dedupe = `terminal:${tab.runningAgent}`;
      if (seen.has(dedupe)) continue;
      seen.add(dedupe);
      out.push({
        key: dedupe,
        runtime: tab.runningAgent,
        label: tab.runningLabel ?? tab.runningAgent,
        source: "terminal",
      });
    }
  }

  return out;
}

export function useLiveIssueWorkers(issue: () => Pick<Issue, "id" | "number">): () => readonly LiveIssueWorker[] {
  const sessions = useSessionsSlice();
  const rail = frame("rail");
  return computed(() => liveIssueWorkersFor(issue(), sessions()?.sessions ?? [], rail() ?? undefined));
}

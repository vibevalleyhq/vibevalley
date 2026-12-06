import type { ChatFeedItem, ChatToolStepProjection, Issue, IssueStatus, Priority, SessionEvent, SessionSwarmState, TodoChecklist } from "@vibevalley/protocol";

export interface HudSubagentItem {
  readonly seq: number;
  readonly title: string;
  readonly agent?: string | undefined;
  readonly stepCount: number;
  readonly status: "running" | "done" | "failed";
  readonly startedAt: number;
  readonly durationMs?: number | undefined;
}

export interface HudEditedFileItem {
  readonly path: string;
  readonly line?: number | undefined;
  readonly canDiff: boolean;
  readonly added: number;
  readonly removed: number;
}

export interface HudIssueItem {
  readonly id: string;
  readonly number: number;
  readonly title: string;
  readonly status: IssueStatus;
  readonly priority: Priority;
  readonly isBound: boolean;
  readonly openQuestions: number;
  readonly openFindings: number;
  readonly hasPr: boolean;
}

export interface TaskHudSummary {
  readonly hasContent: boolean;
  readonly hasActiveWork: boolean;
  readonly pendingCount: number;
  readonly runningSubagents: number;
  readonly totalSubagents: number;
  readonly workingSwarmMembers: number;
  readonly totalSwarmMembers: number;
  readonly todoDone: number;
  readonly todoTotal: number;
  readonly todoPct: number;
  readonly todoActive: boolean;
  readonly todoFailed: boolean;
}

// Includes fullwidth/CJK punctuation delimiters via Unicode escapes.
const ISSUE_REF_RE =
  /(?:^|[\s(\uFF08[\u3010\u300C\u300E"'`,:;\uFF0C\u3002\u3001/#])#(\d{1,6})(?=$|[\s)\uFF09\]\u3011\u300D\u300F"'`,:;\uFF0C\u3002\u3001.!?\uFF01\uFF1F/])/gu;

/** Extracts unique `#NN` issue numbers referenced in conversation steps and current draft, newest first. */
export function extractMentionedIssueNumbers(steps: readonly SessionEvent[], draft = "", limit = 4): number[] {
  const seen = new Set<number>();
  const out: number[] = [];
  const scan = (text: string | undefined) => {
    if (!text || out.length >= limit) return;
    ISSUE_REF_RE.lastIndex = 0;
    let m: RegExpExecArray | null;
    while ((m = ISSUE_REF_RE.exec(text)) !== null) {
      const n = Number.parseInt(m[1] ?? "", 10);
      if (Number.isFinite(n) && n > 0 && !seen.has(n)) {
        seen.add(n);
        out.push(n);
        if (out.length >= limit) return;
      }
    }
  };
  scan(draft);
  for (let i = steps.length - 1; i >= 0 && out.length < limit; i--) {
    const s = steps[i];
    if (s === undefined) continue;
    if (s.type === "user/message" || s.type === "assistant/message") {
      scan(s.text);
    } else if (s.type === "tool/call") {
      const tool = (s.tool ?? "").toLowerCase();
      if (tool.includes("issue")) {
        scan(s.input);
        scan(s.output);
      }
    }
  }
  return out;
}

/** Projects subagent groups from the live chat feed into compact HUD rows (most recent first). */
export function extractHudSubagents(
  feedItems: readonly ChatFeedItem[],
  toolEntriesBySeq: ReadonlyMap<number, ChatToolStepProjection>,
  working: boolean,
): readonly HudSubagentItem[] {
  const out: HudSubagentItem[] = [];
  for (let i = feedItems.length - 1; i >= 0; i--) {
    const item = feedItems[i];
    if (item?.kind !== "subagent") continue;
    const task = item.task;
    if (task.type !== "tool/call") continue;
    const preview = toolEntriesBySeq.get(task.seq)?.preview;
    const subPreview = preview?.kind === "subagent" ? preview : undefined;
    const status: HudSubagentItem["status"] = task.ok === false ? "failed" : task.ok === undefined && working ? "running" : "done";
    out.push({
      seq: task.seq,
      title: subPreview?.description || task.actionText || task.tool || "Subagent",
      agent: subPreview?.agent,
      stepCount: item.steps.length,
      status,
      startedAt: task.time,
      durationMs: item.durationMs,
    });
  }
  return out;
}

/** Collects deduplicated edited files across activity clusters and standalone edit tool calls. */
export function extractHudEditedFiles(
  feedItems: readonly ChatFeedItem[],
  toolEntriesBySeq: ReadonlyMap<number, ChatToolStepProjection>,
): readonly HudEditedFileItem[] {
  const byPath = new Map<string, HudEditedFileItem>();
  const upsert = (path: string, line: number | undefined, canDiff: boolean, added: number, removed: number) => {
    if (!path) return;
    const prev = byPath.get(path);
    if (prev) {
      byPath.set(path, {
        path,
        line: line ?? prev.line,
        canDiff: prev.canDiff || canDiff,
        added: prev.added + added,
        removed: prev.removed + removed,
      });
    } else {
      byPath.set(path, { path, line, canDiff, added, removed });
    }
  };
  for (const item of feedItems) {
    if (item.kind === "activity") {
      for (const file of item.summary.editedFiles) {
        upsert(file.path, file.line ?? undefined, file.canDiff, 0, 0);
      }
      for (const entry of item.steps) {
        if (entry.step.type !== "tool/call") continue;
        const proj = toolEntriesBySeq.get(entry.step.seq);
        if (proj?.preview?.kind === "edit") {
          const targetPath = proj.target?.path ?? proj.preview.path;
          upsert(targetPath, proj.target?.line ?? undefined, proj.target?.canDiff ?? true, proj.preview.added, proj.preview.removed);
        }
      }
    } else if (item.kind === "step" && item.step.type === "tool/call") {
      const proj = toolEntriesBySeq.get(item.step.seq);
      if (proj?.preview?.kind === "edit") {
        const targetPath = proj.target?.path ?? proj.preview.path;
        upsert(targetPath, proj.target?.line ?? undefined, proj.target?.canDiff ?? true, proj.preview.added, proj.preview.removed);
      }
    }
  }
  return [...byPath.values()];
}

/** Matches bound and mentioned issues against the repo issue catalog, bound issue first. */
export function resolveHudIssues(issues: readonly Issue[], sessionId: string, mentionedNumbers: readonly number[], limit = 4): readonly HudIssueItem[] {
  const byNumber = new Map<number, Issue>();
  const bound: Issue[] = [];
  for (const issue of issues) {
    byNumber.set(issue.number, issue);
    if (sessionId.length > 0 && issue.sessions?.some((s) => s === sessionId) === true) {
      bound.push(issue);
    }
  }
  const seen = new Set<string>();
  const out: HudIssueItem[] = [];
  const push = (issue: Issue, isBound: boolean) => {
    if (seen.has(issue.id) || out.length >= limit) return;
    seen.add(issue.id);
    out.push({
      id: issue.id,
      number: issue.number,
      title: issue.title,
      status: issue.status,
      priority: issue.priority,
      isBound,
      openQuestions: issue.questions.length,
      openFindings: issue.findings.filter((f) => !f.resolved).length,
      hasPr: issue.pullRequest !== null && issue.pullRequest !== undefined,
    });
  };
  for (const issue of bound) push(issue, true);
  for (const n of mentionedNumbers) {
    const found = byNumber.get(n);
    if (found) push(found, false);
  }
  return out;
}

/** Computes aggregate glanceable counters for the floating HUD pill and auto-expand state. */
export function summarizeTaskHud(input: {
  readonly todos: TodoChecklist | undefined;
  readonly subagents: readonly HudSubagentItem[];
  readonly swarm: SessionSwarmState | undefined;
  readonly issues: readonly HudIssueItem[];
  readonly editedFiles: readonly HudEditedFileItem[];
  readonly pendingCount: number;
  readonly working: boolean;
}): TaskHudSummary {
  const todoDone = input.todos?.doneCount ?? 0;
  const todoTotal = input.todos?.totalCount ?? 0;
  const todoPct = todoTotal > 0 ? Math.min(100, Math.round((todoDone / todoTotal) * 100)) : 0;
  const todoActive = input.todos !== undefined && (input.todos.inProgressCount > 0 || (input.working && todoDone < todoTotal));
  const todoFailed = (input.todos?.failedCount ?? 0) > 0;
  const runningSubagents = input.subagents.filter((s) => s.status === "running").length;
  const totalSubagents = input.subagents.length;
  const workingSwarmMembers = input.swarm?.members.filter((m) => m.state === "working").length ?? 0;
  const totalSwarmMembers = input.swarm?.members.length ?? 0;
  const hasContent =
    todoTotal > 0 || totalSubagents > 0 || totalSwarmMembers > 0 || input.issues.length > 0 || input.editedFiles.length > 0 || input.pendingCount > 0;
  const hasActiveWork = todoActive || runningSubagents > 0 || workingSwarmMembers > 0 || input.pendingCount > 0;
  return {
    hasContent,
    hasActiveWork,
    pendingCount: input.pendingCount,
    runningSubagents,
    totalSubagents,
    workingSwarmMembers,
    totalSwarmMembers,
    todoDone,
    todoTotal,
    todoPct,
    todoActive,
    todoFailed,
  };
}

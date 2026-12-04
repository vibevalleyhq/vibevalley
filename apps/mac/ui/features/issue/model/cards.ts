import { list, t } from "@vibevalley/i18n";
import {
  type AcceptanceProgress,
  ISSUE_STAGE_WANTS_USER,
  isClosedIssueStatus,
  ISSUE_SCOPE_STATUSES,
  ISSUE_STATUS_SPECS,
  ISSUE_STATUS_TONES,
  type BoardCardPreview,
  type BoardSlice,
  type BoardSummary,
  type Issue,
  type IssueHistory,
  type IssueLane,
  type IssueMove,
  type IssueScope,
  type IssueStageKind,
  type IssueStatus,
  type Missing,
  type Priority,
  type Session,
  type SessionView,
} from "@vibevalley/protocol";
import { IssueLane as IssueLaneSchema } from "@vibevalley/protocol/schema";

import { ago, tookText } from "../../../infra/base/format";
import { omitUndefined } from "../../../infra/base/omit";
import { matches } from "../../../infra/base/search";
import { describeSubagents } from "../../session";
import { endedAt, issueSession, issueTag, type IssueTag, issueTitle, tagOpen, tagText } from "./issue";
import { ownerMatches, statusMatches } from "./meta";

export type Lane = IssueLane;

export const lanes: Lane[] = [...IssueLaneSchema.options];

/** Lane names are the status names: one key per status, so the board, the pickers and the pills never disagree. */
export const laneLabel: Record<Lane, string> = {
  backlog: t("shared.status.backlog"),
  todo: t("shared.status.todo"),
  in_progress: t("shared.status.in_progress"),
  in_review: t("shared.status.in_review"),
  done: t("shared.status.done"),
  canceled: t("shared.status.canceled"),
};

/** The status a lane's header is drawn with: each lane matches its own status. */
export const laneStatus: Record<Lane, IssueStatus> = {
  backlog: "backlog",
  todo: "todo",
  in_progress: "in_progress",
  in_review: "in_review",
  done: "done",
  canceled: "canceled",
};

/** A card says its own status only where its lane does not. */
export const ownStatus = (lane: Lane, status: IssueStatus) => status !== laneStatus[lane];

/** Consistent status pill label across Quick-Peek header and detail inspectors. */
export function cardStatusLabel(card: BoardCard): string {
  if (card.kind === "family") return t(`shared.stage.${card.issue.stage.state}`);
  return t(`shared.status.${card.issue.status}`);
}

export const closedShown = 15;

// The board's and the list's rows.

/** Each issue the board keeps, its sessions found on the farm, in the history, or (one that left after the history was read) as last seen. */
export function boardRows(
  board: BoardSlice | undefined,
  sessions: readonly SessionView[] | undefined,
  history: readonly IssueHistory[] | undefined,
  older: boolean,
  seen: ReadonlyMap<string, Session> = new Map(),
): IssueHistory[] | undefined {
  if (!board) return undefined;
  const read = new Map((history ?? []).map((r) => [r.issue.id, r]));
  const present = new Map<string, Session>((sessions ?? []).map((s) => [s.id, s]));
  const live = board.issues.flatMap((issue): IssueHistory[] => {
    const summary = board.boardSummary.byIssue[issue.id];
    if (summary === undefined) return [];
    const row = read.get(issue.id);
    return [
      {
        issue,
        summary,
        sessions: (issue.sessions ?? []).flatMap((id) => present.get(id) ?? row?.sessions.find((s) => s.id === id) ?? seen.get(id) ?? []),
        missingSessions: (row?.missingSessions ?? []).filter((id) => (issue.sessions ?? []).includes(id) && !present.has(id)),
      },
    ];
  });
  if (!older || !history) return live;
  const kept = new Set(board.issues.map((i) => i.id));
  return [...live, ...history.filter((r) => !kept.has(r.issue.id))];
}

/** Tracks board sequence, every issue's status + sessions, and active farm sessions so non-session transitions invalidate issue history too. */
export const historyKey = (board: BoardSlice | undefined, sessions: readonly SessionView[] | undefined): string =>
  board
    ? `${board.seq}|${board.issues.map((i) => `${i.id}:${i.status}:${(i.sessions ?? []).join(",")}`).join(";")}|${(sessions ?? []).map((s) => s.id).join(",")}`
    : "";

/** The palette's names (src/style.css) a mark or flag is tinted with. */
export type Tone = "berry" | "wheat" | "water" | "leaf" | "faint" | "muted";

/** Status tone for each issue stage badge. */
const stageTone: Record<IssueStageKind, Tone> = {
  draft: "faint",
  queued: "faint",
  working: "water",
  asking: "wheat",
  reviewing: "wheat",
  stuck: "berry",
  done: "leaf",
  canceled: "faint",
};

/** A move on its way: `moving` until the frame shows it, `failed` with why until retried or let go. */
export interface CardMove {
  readonly key: string;
  readonly state: "moving" | "failed";
  readonly reason?: string;
  readonly fix?: Missing;
}

/** `move`: the user's move of it on its way (moves.ts), laid over the lane the frame gives. */
export type BoardCard = (
  | { kind: "todo"; id: string; lane: Lane; issue: Issue }
  /** `sessions` are the real live and ended ones, oldest first; `session` the one on the farm now. */
  | { kind: "issue"; id: string; lane: Lane; issue: Issue; sessions: Session[]; tag: IssueTag; session?: SessionView }
  | { kind: "missing"; id: string; lane: Lane; issue: Issue; missing: string[] }
  /** An issue for the orchestrator: open while the orchestrator works on it, closed once it has answered; never dragged. */
  | { kind: "orchestrator"; id: string; lane: Lane; issue: Issue }
  | {
      kind: "family";
      id: string;
      lane: Lane;
      issue: Issue;
      children: Issue[];
      progress?: { readonly done: number; readonly inReview?: number; readonly total: number };
    }
) & { readonly move?: CardMove; readonly preview?: BoardCardPreview };

export const cardRepo = (c: BoardCard) => c.issue.repo;
export const cardAgent = (c: BoardCard) => c.issue.assignedAgent;
const cardTags = (c: BoardCard) => c.issue.tags ?? [];

/** One card per row, of the kind and in the lane the server's `BoardIssueSummary` gives it. */
export function buildCards(rows: IssueHistory[], sessions: readonly SessionView[] | undefined): BoardCard[] {
  const cards: BoardCard[] = [];
  const families = new Map<string, Issue[]>();
  for (const row of rows) {
    if (!row.issue.parent) continue;
    const children = families.get(row.issue.parent) ?? [];
    children.push(row.issue);
    families.set(row.issue.parent, children);
  }
  for (const row of rows) {
    const { issue, summary } = row;
    const base = {
      id: issue.id,
      lane: summary.lane,
      issue,
      ...(summary.preview !== undefined ? { preview: summary.preview } : {}),
    };
    switch (summary.cardKind) {
      case "family": {
        const children = families.get(issue.id) ?? [];
        const inReview = children.filter((child) => child.status === ISSUE_STATUS_SPECS.in_review.status).length;
        cards.push({ kind: "family", ...base, children, progress: { done: summary.familyDone, inReview, total: summary.familyTotal } });
        break;
      }
      case "orchestrator":
        cards.push({ kind: "orchestrator", ...base });
        break;
      case "todo":
        cards.push({ kind: "todo", ...base });
        break;
      case "issue":
        if (row.missingSessions.length > 0 || row.sessions.length === 0) cards.push({ kind: "missing", ...base, missing: row.missingSessions });
        else
          cards.push(
            omitUndefined({
              kind: "issue" as const,
              ...base,
              sessions: row.sessions,
              tag: issueTag(issue),
              session: issueSession(sessions, issue),
            }),
          );
        break;
    }
  }
  return cards;
}

/** Whether the displayed cards match the unfiltered frame projection with no older history or in-flight optimistic moves. */
function usesSummaryLaneCounts(summary: BoardSummary | undefined, cards: readonly BoardCard[], filtered: boolean, older: boolean): summary is BoardSummary {
  return summary !== undefined && !filtered && !older && cards.every((c) => c.move === undefined);
}

/** Unified lane count shared by wide column headers and narrow lane tabs. */
export function laneCountOf(lane: Lane, cards: readonly BoardCard[], summary: BoardSummary | undefined, filtered: boolean, older: boolean): number {
  if (usesSummaryLaneCounts(summary, cards, filtered, older)) {
    switch (lane) {
      case "in_progress":
        return summary.laneCounts.inProgress;
      case "in_review":
        return summary.laneCounts.inReview;
      case "backlog":
      case "todo":
      case "done":
      case "canceled":
        return summary.laneCounts[lane];
    }
  }
  return cards.filter((c) => c.lane === lane).length;
}

function cardWords(c: BoardCard): (string | undefined)[] {
  const tags = c.issue.tags ?? [];
  switch (c.kind) {
    case "family":
    case "todo":
    case "missing":
      return [c.issue.title, c.issue.description, c.issue.repo, ...tags];
    case "issue": {
      const head = c.sessions.at(-1);
      return [c.issue.title, c.issue.description, head?.name, c.issue.repo, c.issue.id, head?.lastRun?.summary, ...tags];
    }
    case "orchestrator":
      return [c.issue.title, c.issue.description, c.issue.repo, c.issue.id, t("web.issue.card.orchestrator"), ...tags];
  }
}

export interface BoardFilter {
  query: string;
  repo: string;
  agent: string;
  tag: string;
  scope: IssueScope;
  status: string;
  /** "" for anyone, `me` (`OWNER_ME`) for the local user, or an encoded actor ref. */
  owner: string;
}

export const noFilter: BoardFilter = { query: "", repo: "", agent: "", tag: "", scope: "all", status: "", owner: "" };
export const filterAny = (f: BoardFilter) =>
  f.query.trim() !== "" || f.repo !== "" || f.agent !== "" || f.tag !== "" || f.scope !== "all" || f.status !== "" || f.owner !== "";
export const filterShows = (f: BoardFilter, c: BoardCard) =>
  ISSUE_SCOPE_STATUSES[f.scope].includes(c.issue.status) &&
  statusMatches(f.status, c.issue) &&
  (f.repo === "" || cardRepo(c) === f.repo) &&
  (f.agent === "" || cardAgent(c) === f.agent) &&
  (f.tag === "" || cardTags(c).includes(f.tag)) &&
  ownerMatches(f.owner, c.issue.owner) &&
  matches(f.query, cardWords(c));

/** What a card and a list row both show. `detail` is everything else: it is the hover tip. */
export interface CardLook {
  /** The issue's display number, such as #12. */
  number?: string;
  title: string;
  status: IssueStatus;
  statusTone?: Tone;
  priority?: Priority;
  flags: { text: string; tone: Tone }[];
  detail: string;
  wait?: string;
  progress?: { done: number; inReview?: number; total: number };
  /** The acceptance table's tally, when it has rows. */
  acceptance?: AcceptanceProgress;
}

const numberOf = (i: Issue) => `#${i.number}`;

export function cardLook(c: BoardCard, nameOf: (agent: string) => string, issues: readonly Issue[] | ReadonlyMap<string, Issue>, now: number): CardLook {
  const look = lookOf(c, nameOf, issues, now);
  const acceptance = c.kind === "todo" || c.kind === "issue" ? c.issue.acceptance : undefined;
  return acceptance !== undefined && acceptance.total > 0 ? { ...look, acceptance } : look;
}

function lookOf(c: BoardCard, nameOf: (agent: string) => string, issues: readonly Issue[] | ReadonlyMap<string, Issue>, now: number): CardLook {
  const flags: CardLook["flags"] = [];
  const lines: string[] = [];
  switch (c.kind) {
    case "family":
      return {
        number: numberOf(c.issue),
        title: c.issue.title,
        status: c.issue.status,
        priority: c.issue.priority,
        flags: c.issue.stage.state === "draft" ? [] : [{ text: t(`shared.stage.${c.issue.stage.state}`), tone: stageTone[c.issue.stage.state] }],
        detail: c.issue.description,
        progress: c.progress ?? {
          done: c.children.filter((child) => isClosedIssueStatus(child.status)).length,
          inReview: c.children.filter((child) => child.status === ISSUE_STATUS_SPECS.in_review.status).length,
          total: c.children.length,
        },
      };
    case "todo": {
      const item = c.issue;
      if (item.refining) flags.push({ text: t("web.issue.card.refining", { name: item.refining.name }), tone: "water" });
      if (item.queuedAt !== undefined) flags.push({ text: t("web.issue.card.queued"), tone: "water" });
      if (item.cron !== undefined) flags.push({ text: t("web.issue.card.cron"), tone: "faint" });
      const agent = item.assignedAgent;
      lines.push(agent === undefined ? t("web.issue.card.noHelper") : nameOf(agent));
      if (agent === undefined || item.repo === undefined) lines.push(t("web.issue.card.pickFirst"));
      lines.push(
        item.queuedAt !== undefined
          ? t("web.issue.card.waiting", { ago: ago(item.queuedAt, now) })
          : t("web.issue.card.written", { ago: ago(item.createdAt, now) }),
      );
      return { number: numberOf(item), title: item.title, status: item.status, priority: item.priority, flags, detail: lines.join("\n") };
    }
    case "issue": {
      const { issue, sessions, tag, session } = c;
      const head = sessions.at(-1);
      if (!head) {
        return { number: numberOf(issue), title: issueTitle(issue, issues), status: issue.status, priority: issue.priority, flags, detail: "" };
      }
      const first = sessions[0] ?? head;
      const phase = session?.phase;
      const now0 = session ?? head;
      // The board says what the page says: the stage, when it waits on the user.
      // A stuck issue says why on the board as on its page (conflict).
      const st = issue.stage;
      if (ISSUE_STAGE_WANTS_USER[st.state])
        flags.push({
          text: st.stuck
            ? t("shared.join.labeled", { label: t(`shared.stage.${st.state}`), text: t(`shared.stuck.${st.stuck}`) })
            : t(`shared.stage.${st.state}`),
          tone: stageTone[st.state],
        });
      if (issue.canceled === "lost") flags.push({ text: t("web.issue.card.lost"), tone: "berry" });
      if (issue.cron !== undefined) flags.push({ text: t("web.issue.card.cron"), tone: "faint" });
      lines.push(head.name);
      if (phase?._tag === "working" && phase.quietSince !== undefined) lines.push(t("web.issue.card.quiet", { took: tookText(now - phase.quietSince) }));
      if (sessions.length > 1) lines.push(t("web.issue.card.nth", { n: sessions.length }));
      const runs = Math.round(now0.runs);
      const cny = now0.spent?.cny;
      const took = tagOpen(tag)
        ? t("web.issue.card.open", { took: tookText(now - head.hiredAt) })
        : t("web.issue.card.used", { took: tookText((issue.closedAt ?? endedAt(head) ?? now) - first.hiredAt) });
      lines.push(
        [
          tag === "working" ? t("web.issue.card.run", { n: runs + 1 }) : t("web.issue.card.runs", { n: runs }),
          took,
          ...(cny !== undefined ? [`¥${cny.toFixed(2)}`] : []),
        ].join(" · "),
      );
      const said = now0.lastRun?.summary;
      if (tag === "waiting" && said) lines.push(said);
      const subagents = session?.subagents;
      const wait =
        subagents && subagents.waits.length > 0
          ? describeSubagents(subagents)
              .waits.map((entry) => entry.text)
              .join(" · ")
          : undefined;
      if (wait) lines.push(wait);
      if (!tagOpen(tag)) lines.push(`${tagText(issue)} · ${ago(issue.closedAt ?? endedAt(head) ?? head.hiredAt, now)}`);
      return omitUndefined({
        number: numberOf(issue),
        title: issueTitle(issue, issues),
        status: issue.status,
        wait,
        statusTone: issue.canceled === "lost" ? ("berry" as const) : undefined,
        priority: issue.priority,
        flags,
        detail: lines.join("\n"),
      });
    }
    case "orchestrator": {
      const { issue } = c;
      if (issue.cron !== undefined) flags.push({ text: t("web.issue.card.cron"), tone: "faint" });
      const tag = issueTag(issue);
      lines.push(tagOpen(tag) ? t("web.issue.card.orchestratorWorking") : `${tagText(issue)} · ${ago(issue.closedAt ?? issue.createdAt, now)}`);
      return { number: numberOf(issue), title: issue.title, status: issue.status, priority: issue.priority, flags, detail: lines.join("\n") };
    }
    case "missing":
      flags.push({ text: t("web.issue.card.missingFlag"), tone: "berry" });
      return {
        number: numberOf(c.issue),
        title: c.issue.title,
        status: c.issue.status,
        priority: c.issue.priority,
        flags,
        detail: t("web.issue.card.missing", { what: list(c.missing) }),
      };
  }
}

function stageUrgencyTone(stage: IssueStageKind): "wheat" | "berry" | undefined {
  switch (stage) {
    case "asking":
    case "reviewing":
      return "wheat";
    case "stuck":
      return "berry";
    case "draft":
    case "queued":
    case "working":
    case "done":
    case "canceled":
      return undefined;
  }
}

/** Left accent border tone for user-blocking board cards (`wheat` for waiting, `berry` for stuck/missing). */
/** Only an emphasis the lane does not already say: a card waiting for review in the review lane is just that lane's card. */
export function cardUrgencyTone(card: BoardCard): "wheat" | "berry" | undefined {
  const tone = laneNeutralUrgency(card);
  return tone === "wheat" && card.lane === "in_review" ? undefined : tone;
}

function laneNeutralUrgency(card: BoardCard): "wheat" | "berry" | undefined {
  switch (card.kind) {
    case "issue":
    case "family":
      return stageUrgencyTone(card.issue.stage.state);
    case "missing":
      return stageUrgencyTone(card.issue.stage.state) ?? "berry";
    case "todo":
      return ISSUE_STATUS_TONES[card.issue.status] === "wheat" ? "wheat" : undefined;
    case "orchestrator":
      return undefined;
  }
}

/** What dropping the card on `to` does, as the server says (`Issue.moves`); undefined where it may not go. */
export function cardMove(c: BoardCard, to: Lane): IssueMove | undefined {
  if (c.kind === "orchestrator" || c.lane === to) return undefined;
  return c.issue.moves.find((m) => m.to === to)?.does;
}

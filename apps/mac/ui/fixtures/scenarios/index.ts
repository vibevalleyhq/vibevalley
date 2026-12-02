import {
  type ChatMessage,
  type IssueHistory,
  type IssueRetroReport,
  LOCAL_USER_PARTICIPANT,
  type MorningDigest,
  type RetroWindow,
  type SessionEventPage,
  type SliceBundle,
} from "@vibevalley/protocol";
import { SessionEventPage as SessionEventPageSchema, SliceBundle as SliceBundleSchema } from "@vibevalley/protocol/schema";

import type { FixtureResponses } from "../../infra/fixtures";
import { settings as baseSettings } from "../chat";
import denseEvents from "../trajectory/dense.json";
import edgeEvents from "../trajectory/edge.json";
import emptyEvents from "../trajectory/empty.json";
import extremeEvents from "../trajectory/extreme.json";
import minimalEvents from "../trajectory/minimal.json";
import typicalEvents from "../trajectory/typical.json";
import { responses as baseResponses } from "../workbench";
import denseRaw from "./dense/state.json";
import edgeRaw from "./edge/state.json";
import emptyRaw from "./empty/state.json";
import extremeRaw from "./extreme/state.json";
import minimalRaw from "./minimal/state.json";
import typicalRaw from "./typical/state.json";

export const SCENARIO_NOW = 1_795_194_443_624;

export type ScenarioDensity = "empty" | "minimal" | "typical" | "dense" | "extreme" | "edge";

const MIN_MS = 60_000;

function buildHistory(bundle: SliceBundle): IssueHistory[] {
  const byId = new Map<string, (typeof bundle.sessions.sessions)[number]>(bundle.sessions.sessions.map((s) => [s.id, s]));
  return bundle.board.issues.flatMap((issue) => {
    const summary = bundle.board.boardSummary.byIssue[issue.id];
    if (summary === undefined) return [];
    const sessions = issue.assignments.flatMap((a) => a.executions.map((e) => byId.get(e.session))).filter((s): s is NonNullable<typeof s> => s !== undefined);
    return [{ issue, summary, sessions, missingSessions: [] }];
  });
}

function emptyRetro(window: RetroWindow): IssueRetroReport {
  return {
    window,
    generatedAt: SCENARIO_NOW,
    totalIssues: 0,
    openCount: 0,
    completedCount: 0,
    canceledCount: 0,
    cycleTime: { sampleCount: 0 },
    reviewWait: { sampleCount: 0 },
    withDueCount: 0,
    withoutDueCount: 0,
    onTimeCount: 0,
    overdueCount: 0,
    upcomingDueCount: 0,
    reworkIssueCount: 0,
    totalFindingsCount: 0,
    unresolvedFindingsCount: 0,
    overdueItems: [],
    reworkItems: [],
    byRepo: [],
    byTag: [],
    byAgent: [],
  };
}

function emptyDigest(): MorningDigest {
  return {
    generatedAt: SCENARIO_NOW,
    windowStart: SCENARIO_NOW - 86_400_000,
    windowEnd: SCENARIO_NOW,
    progress: {
      asking: [],
      reviewing: [],
      stuck: [],
      working: [],
      completedRecent: [],
      runsTotal: 0,
      runsCompleted: 0,
      runsFailed: 0,
      runsInterrupted: 0,
      tokensSpent: 0,
    },
    repoHealth: [],
    triage: [],
  };
}

function buildMessages(density: ScenarioDensity, now: number): ChatMessage[] {
  if (density === "empty") return [];
  const sample = (baseResponses["channel.message.list"] as ChatMessage[] | undefined) ?? [];
  const anchored = sample.map((m, idx) => ({
    ...m,
    at: now - (sample.length - idx) * MIN_MS,
    ...(m.edited !== undefined ? { edited: now - 90_000 } : {}),
    ...(m.pinned !== undefined ? { pinned: now - 60_000 } : {}),
    ...(m.deleted !== undefined ? { deleted: now - 30_000 } : {}),
  }));
  if (density === "minimal") return anchored.slice(0, 2);
  if (density === "typical" || density === "extreme" || density === "edge") return anchored;

  const extra = Array.from({ length: 80 - anchored.length }, (_, i) => {
    const n = anchored.length + i + 1;
    return {
      id: `m-dense-${n}` as ChatMessage["id"],
      number: n,
      channel: "general",
      from: i % 2 === 0 ? LOCAL_USER_PARTICIPANT : "w1",
      actor:
        i % 2 === 0
          ? ({ kind: "user", id: LOCAL_USER_PARTICIPANT, name: "你" } as const)
          : ({ kind: "agent", id: "laozhou", role: "worker", name: "老周" } as const),
      name: i % 2 === 0 ? "你" : "老周",
      kind: i % 5 === 0 ? ("report" as const) : ("chat" as const),
      text: i % 4 === 0 ? `第 ${n} 条消息：\n\`\`\`ts\nexport const step${n} = () => ${n};\n\`\`\`` : `第 ${n} 条高密压测消息：核对工单状态与增量帧同步 #18`,
      at: now - (80 - n) * 20_000,
      revision: 1,
      mentions: [],
      spoken: false,
      reactions: [],
      attachments: [],
      embeds: [],
      outcome: null,
    } satisfies ChatMessage;
  });
  return [...anchored, ...extra];
}

function responsesFor(density: ScenarioDensity, bundle: SliceBundle): FixtureResponses {
  const assetsDir = { path: decodeURI(new URL("../../../../../assets", import.meta.url).pathname) };
  const messages = buildMessages(density, SCENARIO_NOW);
  const firstIssue = bundle.board.issues[0];

  if (density === "empty") {
    return {
      ...baseResponses,
      "host.assetsDir": assetsDir,
      "agent.list": [],
      "agent.template.list": [],
      "agent.validate": [],
      "skill.list": [],
      "repo.list": [],
      "runtime.list": [],
      "issue.history.list": [],
      "issue.retro.get": emptyRetro("7d"),
      "issue.digest.get": emptyDigest(),
      "issue.triage.list": [],
      "issue.run.list": [],
      "issue.timeline.get": { milestones: [] },
      "issue.diff.get": { repo: "", base: "", commits: [], files: [], uncommitted: [], conflicts: [], behind: 0 },
      "issue.conversation.get": null,
      "issue.comment.list": [],
      "issue.comment.create": { seq: bundle.seq + 1 },
      "issue.comment.delete": undefined,
      "session.approval.list": [],
      "channel.message.list": [],
      "channel.pin.list": [],
      "channel.message.search": [],
      "session.list": [],
      "session.event.list": eventPages.empty,
      "note.list": [],
      "note.suggestion.list": [],
      "library.item.list": [],
      "memory.list": { memories: [], sources: [] },
      "setting.get": { ...baseSettings, deepseekApiKey: { source: null } },
    };
  }

  return {
    ...baseResponses,
    "host.assetsDir": assetsDir,
    "session.approval.list": [],
    "issue.history.list": buildHistory(bundle),
    "issue.retro.get": emptyRetro("7d"),
    "issue.digest.get": emptyDigest(),
    "issue.triage.list": [],
    "issue.timeline.get": {
      milestones: [
        { at: SCENARIO_NOW - 40 * MIN_MS, kind: "opened", text: "写下这张工单" },
        { at: SCENARIO_NOW - 20 * MIN_MS, kind: "started", who: "老周", text: "开始处理", run: "run-1" },
        { at: SCENARIO_NOW - 6 * MIN_MS, kind: "reported", who: "老周", text: "交回来了", said: "已提交修改并补充测试。", run: "run-1" },
      ],
      spent: { tokens: 182_400, cny: 0.42 },
    },
    ...(firstIssue !== undefined ? { "issue.status.update": { ...firstIssue, seq: bundle.seq + 1 } } : {}),
    "issue.comment.list": [],
    "issue.comment.create": { seq: bundle.seq + 1 },
    "issue.comment.delete": undefined,
    "channel.message.list": messages,
    "channel.pin.list": messages.filter((m) => m.pinned !== undefined),
    "session.list": bundle.sessions.sessions,
    "session.event.list": eventPages[density],
    "library.item.list": [
      {
        attachment: { id: "lib-poster", name: "海报.png", type: "image/png", size: 482_113 },
        origin: { kind: "generated", job: "job-img-ready", jobKind: "image" },
        addedAt: SCENARIO_NOW - 30 * MIN_MS,
        lastAt: SCENARIO_NOW - 30 * MIN_MS,
      },
      {
        attachment: { id: "lib-standup", name: "周会录音.m4a", type: "audio/mp4", size: 3_204_882 },
        origin: { kind: "uploaded", channel: "general" },
        addedAt: SCENARIO_NOW - 3 * 60 * MIN_MS,
        lastAt: SCENARIO_NOW - 60 * MIN_MS,
      },
    ],
  };
}

function asBundle(raw: unknown): SliceBundle {
  return SliceBundleSchema.parse(raw);
}

/**
 * Each scenario's `session.event.list` answer, as the server projects it: `vibevalley_core::scenario::session_event_page`
 * writes `fixtures/trajectory/<density>.json` (`export_scenarios`), so the trajectory views read a real projection.
 */
const eventPages: Record<ScenarioDensity, SessionEventPage> = {
  empty: SessionEventPageSchema.parse(emptyEvents),
  minimal: SessionEventPageSchema.parse(minimalEvents),
  typical: SessionEventPageSchema.parse(typicalEvents),
  dense: SessionEventPageSchema.parse(denseEvents),
  extreme: SessionEventPageSchema.parse(extremeEvents),
  edge: SessionEventPageSchema.parse(edgeEvents),
};

const rawBundles: Record<ScenarioDensity, SliceBundle> = {
  empty: asBundle(emptyRaw),
  minimal: asBundle(minimalRaw),
  typical: asBundle(typicalRaw),
  dense: asBundle(denseRaw),
  extreme: asBundle(extremeRaw),
  edge: asBundle(edgeRaw),
};

export const scenarios: Record<ScenarioDensity, { state: SliceBundle; responses: FixtureResponses }> = {
  empty: { state: rawBundles.empty, responses: responsesFor("empty", rawBundles.empty) },
  minimal: { state: rawBundles.minimal, responses: responsesFor("minimal", rawBundles.minimal) },
  typical: { state: rawBundles.typical, responses: responsesFor("typical", rawBundles.typical) },
  dense: { state: rawBundles.dense, responses: responsesFor("dense", rawBundles.dense) },
  extreme: { state: rawBundles.extreme, responses: responsesFor("extreme", rawBundles.extreme) },
  edge: { state: rawBundles.edge, responses: responsesFor("edge", rawBundles.edge) },
};

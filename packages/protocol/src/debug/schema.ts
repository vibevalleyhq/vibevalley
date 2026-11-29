import { z } from "zod";

import type { Codec } from "../codec";
import { EventTokens, SessionEvent } from "../session/schema";
import {
  DebugBundleResult,
  DebugCacheStat,
  DebugCollabClock,
  DebugCollabNoteState,
  DebugCollabPresence,
  DebugGraph,
  DebugGraphClient,
  DebugGraphSession,
  DebugOverrideConfig,
  DebugOverview,
  DebugRuntimeSummary,
  DebugStateCounts,
  DebugTimelineEvent,
  DebugTimelineLane,
  DebugTimelinePage,
  DebugTimelineQuery,
  DebugTrajectoryExportRequest,
  DebugTrajectoryExportResult,
  DebugTrajectoryGetRequest,
  DebugTrajectoryKind,
  DebugTrajectoryRawEntry,
  DebugTrajectorySubagentNode,
} from "./schema.gen";
import type * as T from "./shapes.gen";

export {
  DebugBundleResult,
  DebugCacheStat,
  DebugCollabClock,
  DebugCollabNoteState,
  DebugCollabPresence,
  DebugGraph,
  DebugGraphClient,
  DebugGraphSession,
  DebugOverrideConfig,
  DebugOverview,
  DebugRuntimeSummary,
  DebugStateCounts,
  DebugTimelineEvent,
  DebugTimelineLane,
  DebugTimelinePage,
  DebugTimelineQuery,
  DebugTrajectoryExportRequest,
  DebugTrajectoryExportResult,
  DebugTrajectoryGetRequest,
  DebugTrajectoryKind,
  DebugTrajectoryRawEntry,
  DebugTrajectorySubagentNode,
};

export const DebugTrajectorySummary = z.object({
  id: z.string(),
  kind: DebugTrajectoryKind,
  title: z.string(),
  runtime: z.string(),
  status: z.string(),
  updatedAt: z.number(),
  eventCount: z.number(),
  hasVoyageRecord: z.boolean(),
  hasSilentError: z.boolean(),
  tokens: z.exactOptional(EventTokens),
}) satisfies Codec<T.DebugTrajectorySummary>;

export const DebugTrajectoryTurn = z.object({
  index: z.number(),
  prompt: z.exactOptional(z.string()),
  startedAt: z.number(),
  endedAt: z.exactOptional(z.number()),
  durationMs: z.exactOptional(z.number()),
  events: z.array(SessionEvent),
  rawEntries: z.array(DebugTrajectoryRawEntry),
  tokens: z.exactOptional(EventTokens),
  silentErrors: z.array(z.string()),
  traceIds: z.array(z.number()),
}) satisfies Codec<T.DebugTrajectoryTurn>;

export const DebugTrajectoryDetail = z.object({
  summary: DebugTrajectorySummary,
  systemPrompt: z.exactOptional(z.string()),
  turns: z.array(DebugTrajectoryTurn),
  subagentPaths: z.array(z.string()),
  subagentNodes: z.array(DebugTrajectorySubagentNode),
  voyageRecordCount: z.number(),
}) satisfies Codec<T.DebugTrajectoryDetail>;

export const DebugStateCache = z.object({
  seq: z.number(),
  sliceSeqs: z.record(z.string(), z.number()),
  sliceWatchers: z.record(z.string(), z.number()),
  counts: DebugStateCounts,
  caches: z.array(DebugCacheStat),
  collab: z.array(DebugCollabNoteState),
}) satisfies Codec<T.DebugStateCache>;

export const DebugSnapshot = z.object({
  overview: DebugOverview,
  routes: z.unknown(),
  overrides: DebugOverrideConfig,
  graph: DebugGraph,
  stateCache: DebugStateCache,
  recentTimeline: z.array(DebugTimelineEvent),
}) satisfies Codec<T.DebugSnapshot>;

// Generated from crates/protocol/src/contract (vp run protocol:ts). Do not edit.

import { z } from "zod";

import type { Codec } from "../codec";
import { SessionId } from "../common/schema.gen";
import * as T from "./shapes.gen";

export const AchievementCategory = z.enum(T.AchievementCategoryValues) satisfies Codec<T.AchievementCategory>;
export const ShopItemKind = z.enum(T.ShopItemKindValues) satisfies Codec<T.ShopItemKind>;
export const DailyTaskKind = z.enum(T.DailyTaskKindValues) satisfies Codec<T.DailyTaskKind>;
export const Crop = z.enum(T.CropValues) satisfies Codec<T.Crop>;
export const BadgeTone = z.enum(T.BadgeToneValues) satisfies Codec<T.BadgeTone>;
export const LedgerEntryMomentKind = z.enum(T.LedgerEntryMomentKindValues) satisfies Codec<T.LedgerEntryMomentKind>;

export const AchievementTier = z.object({
  need: z.number(),
  title: z.string(),
  coins: z.number(),
  reached: z.string(),
}) satisfies Codec<T.AchievementTier>;

export const Achievement = z.object({
  id: z.string(),
  category: AchievementCategory,
  title: z.string(),
  detail: z.string(),
  unit: z.exactOptional(z.string()),
  wearable: z.boolean(),
  tiers: z.array(AchievementTier),
}) satisfies Codec<T.Achievement>;

export const AchievementStanding = z.object({
  id: z.string(),
  tier: z.number(),
  count: z.number(),
  next: z.exactOptional(z.number()),
}) satisfies Codec<T.AchievementStanding>;

export const AchievementList = z.object({
  items: z.array(Achievement),
  standings: z.array(AchievementStanding),
}) satisfies Codec<T.AchievementList>;

export const Unlock = z.object({
  id: z.string(),
  tier: z.number(),
  at: z.number(),
}) satisfies Codec<T.Unlock>;

export const AgentTally = z.object({
  hired: z.number(),
  harvested: z.number(),
  failed: z.number(),
}) satisfies Codec<T.AgentTally>;

export const ProgressTitle = z.object({
  id: z.string(),
  tier: z.number(),
}) satisfies Codec<T.ProgressTitle>;

export const YardDecorationPlacement = z.object({
  asset: z.string(),
  x: z.number(),
  z: z.number(),
  yawDeg: z.number(),
  scale: z.number(),
}) satisfies Codec<T.YardDecorationPlacement>;

export const YardDecoration = z.object({
  id: z.string(),
  asset: z.string(),
  title: z.string(),
  x: z.number(),
  z: z.number(),
  yawDeg: z.number(),
  scale: z.number(),
}) satisfies Codec<T.YardDecoration>;

export const DailyTask = z.object({
  id: z.string(),
  kind: DailyTaskKind,
  title: z.string(),
  detail: z.string(),
  progress: z.number(),
  target: z.number(),
  rewardCoins: z.number(),
  completed: z.boolean(),
  settled: z.boolean(),
  settledAt: z.exactOptional(z.number()),
}) satisfies Codec<T.DailyTask>;

export const DailyTaskBoard = z.object({
  day: z.string(),
  tasks: z.array(DailyTask),
  settledCoinsToday: z.number(),
}) satisfies Codec<T.DailyTaskBoard>;

export const ShopPurchaseRequest = z.object({
  id: z.string(),
}) satisfies Codec<T.ShopPurchaseRequest>;

export const ProgressNews = z.object({
  coins: z.exactOptional(z.number()),
  session: z.exactOptional(SessionId),
  unlocked: z.array(Unlock),
}) satisfies Codec<T.ProgressNews>;

export const FarmLevel = z.object({
  level: z.number(),
  xp: z.number(),
  need: z.number(),
}) satisfies Codec<T.FarmLevel>;

export const Badge = z.object({
  text: z.string(),
  tone: BadgeTone,
}) satisfies Codec<T.Badge>;

export const PlotView = z.object({
  crop: Crop,
  badge: z.exactOptional(Badge),
}) satisfies Codec<T.PlotView>;

export const ChooseTitleRequest = z.object({
  achievement: z.exactOptional(z.string()),
  tier: z.exactOptional(z.number()),
}) satisfies Codec<T.ChooseTitleRequest>;

export const FactProgressChangedStation = z.object({
  id: SessionId,
  station: z.number(),
}) satisfies Codec<T.FactProgressChangedStation>;

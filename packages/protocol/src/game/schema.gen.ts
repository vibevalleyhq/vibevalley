// Generated from crates/protocol/src/contract (vp run protocol:ts). Do not edit.

import { z } from "zod";

import type { Codec } from "../codec";
import * as T from "./shapes.gen";

export const AchievementCategory = z.enum(T.AchievementCategoryValues) satisfies Codec<T.AchievementCategory>;
export const ShopItemKind = z.enum(T.ShopItemKindValues) satisfies Codec<T.ShopItemKind>;
export const DailyTaskKind = z.enum(T.DailyTaskKindValues) satisfies Codec<T.DailyTaskKind>;
export const Crop = z.enum(T.CropValues) satisfies Codec<T.Crop>;
export const BadgeTone = z.enum(T.BadgeToneValues) satisfies Codec<T.BadgeTone>;
export const LedgerEntryMomentKind = z.enum(T.LedgerEntryMomentKindValues) satisfies Codec<T.LedgerEntryMomentKind>;

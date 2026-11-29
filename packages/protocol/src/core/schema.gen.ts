// Generated from crates/protocol/src/contract (vp run protocol:ts). Do not edit.

import { z } from "zod";

import type { Codec } from "../codec";
import * as T from "./shapes.gen";

export const SliceKind = z.enum(T.SliceKindValues) satisfies Codec<T.SliceKind>;
export const NoticeLevel = z.enum(T.NoticeLevelValues) satisfies Codec<T.NoticeLevel>;
export const RetroWindow = z.enum(T.RetroWindowValues) satisfies Codec<T.RetroWindow>;

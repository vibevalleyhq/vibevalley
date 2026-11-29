// Generated from crates/protocol/src/contract (vp run protocol:ts). Do not edit.

import { z } from "zod";

import type { Codec } from "../codec";
import * as T from "./shapes.gen";

export const DebugTimelineLane = z.enum(T.DebugTimelineLaneValues) satisfies Codec<T.DebugTimelineLane>;
export const DebugTrajectoryKind = z.enum(T.DebugTrajectoryKindValues) satisfies Codec<T.DebugTrajectoryKind>;

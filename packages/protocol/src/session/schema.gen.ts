// Generated from crates/protocol/src/contract (vp run protocol:ts). Do not edit.

import { z } from "zod";

import type { Codec } from "../codec";
import * as T from "./shapes.gen";

export const SessionAction = z.enum(T.SessionActionValues) satisfies Codec<T.SessionAction>;
export const SessionController = z.enum(T.SessionControllerValues) satisfies Codec<T.SessionController>;
export const SessionClose = z.enum(T.SessionCloseValues) satisfies Codec<T.SessionClose>;
export const ToolConnectionStatus = z.enum(T.ToolConnectionStatusValues) satisfies Codec<T.ToolConnectionStatus>;
export const SubagentStatus = z.enum(T.SubagentStatusValues) satisfies Codec<T.SubagentStatus>;
export const SubagentStepStatus = z.enum(T.SubagentStepStatusValues) satisfies Codec<T.SubagentStepStatus>;
export const SessionEventType = z.enum(T.SessionEventTypeValues) satisfies Codec<T.SessionEventType>;
export const ToolAction = z.enum(T.ToolActionValues) satisfies Codec<T.ToolAction>;
export const SessionPermissionMode = z.enum(T.SessionPermissionModeValues) satisfies Codec<T.SessionPermissionMode>;
export const SessionPermissionDecision = z.enum(T.SessionPermissionDecisionValues) satisfies Codec<T.SessionPermissionDecision>;
export const RunTriggerKind = z.enum(T.RunTriggerKindValues) satisfies Codec<T.RunTriggerKind>;
export const TrajectoryWaterfallLane = z.enum(T.TrajectoryWaterfallLaneValues) satisfies Codec<T.TrajectoryWaterfallLane>;
export const TodoStepStatus = z.enum(T.TodoStepStatusValues) satisfies Codec<T.TodoStepStatus>;
export const BoardTextTokenKind = z.enum(T.BoardTextTokenKindValues) satisfies Codec<T.BoardTextTokenKind>;
export const SessionSwarmRole = z.enum(T.SessionSwarmRoleValues) satisfies Codec<T.SessionSwarmRole>;
export const SessionSwarmMemberState = z.enum(T.SessionSwarmMemberStateValues) satisfies Codec<T.SessionSwarmMemberState>;

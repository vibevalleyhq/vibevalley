// Generated from crates/protocol/src/contract (vp run protocol:ts). Do not edit.

import { z } from "zod";

import type { Codec } from "../codec";
import * as T from "./shapes.gen";

export const MachinePlatform = z.enum(T.MachinePlatformValues) satisfies Codec<T.MachinePlatform>;
export const MachineStatus = z.enum(T.MachineStatusValues) satisfies Codec<T.MachineStatus>;
export const MachineInputKind = z.enum(T.MachineInputKindValues) satisfies Codec<T.MachineInputKind>;

export const RuntimeRef = z.object({
  machineId: z.string(),
  runtimeId: z.string(),
}) satisfies Codec<T.RuntimeRef>;

// Generated from crates/protocol/src/contract (vp run protocol:ts). Do not edit.

import { z } from "zod";

import type { Codec } from "../codec";
import * as T from "./shapes.gen";

export const RuntimeCapability = z.enum(T.RuntimeCapabilityValues) satisfies Codec<T.RuntimeCapability>;
export const Via = z.enum(T.ViaValues) satisfies Codec<T.Via>;
export const McpHostId = z.enum(T.McpHostIdValues) satisfies Codec<T.McpHostId>;
export const McpTransportKind = z.enum(T.McpTransportKindValues) satisfies Codec<T.McpTransportKind>;
export const McpServerTransportKind = z.enum(T.McpServerTransportKindValues) satisfies Codec<T.McpServerTransportKind>;

// Generated from crates/protocol/src/contract (vp run protocol:ts). Do not edit.

import { z } from "zod";

import type { Codec } from "../codec";
import * as T from "./shapes.gen";

export const MemorySourceKind = z.enum(T.MemorySourceKindValues) satisfies Codec<T.MemorySourceKind>;
export const Missing = z.enum(T.MissingValues) satisfies Codec<T.Missing>;
export const Feature = z.enum(T.FeatureValues) satisfies Codec<T.Feature>;

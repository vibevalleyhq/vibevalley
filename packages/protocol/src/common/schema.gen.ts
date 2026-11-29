// Generated from crates/protocol/src/contract (vp run protocol:ts). Do not edit.

import { z } from "zod";

import type { Codec } from "../codec";
import * as T from "./shapes.gen";

export const ActorKind = z.enum(T.ActorKindValues) satisfies Codec<T.ActorKind>;
export const AgentRole = z.enum(T.AgentRoleValues) satisfies Codec<T.AgentRole>;
export const Outcome = z.enum(T.OutcomeValues) satisfies Codec<T.Outcome>;
export const KeySource = z.enum(T.KeySourceValues) satisfies Codec<T.KeySource>;
export const Locale = z.enum(T.LocaleValues) satisfies Codec<T.Locale>;
export const CompareAnnotationSide = z.enum(T.CompareAnnotationSideValues) satisfies Codec<T.CompareAnnotationSide>;
export const CompareAnnotationTone = z.enum(T.CompareAnnotationToneValues) satisfies Codec<T.CompareAnnotationTone>;

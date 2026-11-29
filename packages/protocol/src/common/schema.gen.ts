// Generated from crates/protocol/src/contract (vp run protocol:ts). Do not edit.

import { z } from "zod";

import type { Codec } from "../codec";
import * as T from "./shapes.gen";

/** A string read as one kind of id. The only place a plain string becomes a branded one without a check of its own. */
const branded = <B extends T.Branded<string>>(): z.ZodType<B, string> =>
  // oxlint-disable-next-line typescript/no-unsafe-type-assertion -- a brand is a promise about where the string came from, not a shape to check
  z.string().transform((s) => s as B);

export const IssueId = branded<T.IssueId>();
export const SessionId = branded<T.SessionId>();
export const NoteId = branded<T.NoteId>();
export const SuggestionId = branded<T.SuggestionId>();
export const MessageId = branded<T.MessageId>();

export const ActorKind = z.enum(T.ActorKindValues) satisfies Codec<T.ActorKind>;
export const AgentRole = z.enum(T.AgentRoleValues) satisfies Codec<T.AgentRole>;
export const Outcome = z.enum(T.OutcomeValues) satisfies Codec<T.Outcome>;
export const KeySource = z.enum(T.KeySourceValues) satisfies Codec<T.KeySource>;
export const Locale = z.enum(T.LocaleValues) satisfies Codec<T.Locale>;
export const CompareAnnotationSide = z.enum(T.CompareAnnotationSideValues) satisfies Codec<T.CompareAnnotationSide>;
export const CompareAnnotationTone = z.enum(T.CompareAnnotationToneValues) satisfies Codec<T.CompareAnnotationTone>;

export const Validation = z.object({
  problem: z.string(),
}) satisfies Codec<T.Validation>;

export const Spent = z.object({
  tokens: z.number(),
  cny: z.exactOptional(z.number()),
}) satisfies Codec<T.Spent>;

export const Retry = z.object({
  attempt: z.number(),
  of: z.exactOptional(z.number()),
}) satisfies Codec<T.Retry>;

export const Preview = z.object({
  does: z.array(z.string()),
}) satisfies Codec<T.Preview>;

export const Applied = z.object({
  seq: z.number(),
}) satisfies Codec<T.Applied>;

export const KeyStatus = z.object({
  source: KeySource.nullable(),
  hint: z.exactOptional(z.string()),
}) satisfies Codec<T.KeyStatus>;

export const CompareImage = z.object({
  attachment: z.exactOptional(z.string()),
  url: z.exactOptional(z.string()),
  label: z.exactOptional(z.string()),
}) satisfies Codec<T.CompareImage>;

export const CompareAnnotation = z.object({
  n: z.number(),
  side: z.exactOptional(CompareAnnotationSide),
  rect: z.tuple([z.number(), z.number(), z.number(), z.number()]),
  tone: z.exactOptional(CompareAnnotationTone),
  note: z.string(),
}) satisfies Codec<T.CompareAnnotation>;

export const CompareSpec = z.object({
  title: z.exactOptional(z.string()),
  before: z.exactOptional(CompareImage),
  after: z.exactOptional(CompareImage),
  image: z.exactOptional(CompareImage),
  annotations: z.exactOptional(z.array(CompareAnnotation)),
}) satisfies Codec<T.CompareSpec>;

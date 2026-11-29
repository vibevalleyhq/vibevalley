import { z } from "zod";

import type { Codec } from "../codec";
import {
  ActorKind,
  AgentRole,
  Applied,
  CompareAnnotation,
  CompareAnnotationSide,
  CompareAnnotationTone,
  CompareImage,
  CompareSpec,
  IssueId,
  KeyStatus,
  Locale,
  MessageId,
  NoteId,
  Outcome,
  Preview,
  Retry,
  SessionId,
  Spent,
  SuggestionId,
  Validation,
} from "./schema.gen";
import type * as T from "./shapes";

export {
  ActorKind,
  Applied,
  CompareAnnotation,
  CompareAnnotationSide,
  CompareAnnotationTone,
  CompareImage,
  CompareSpec,
  IssueId,
  KeyStatus,
  Locale,
  MessageId,
  NoteId,
  Outcome,
  Preview,
  Retry,
  SessionId,
  Spent,
  SuggestionId,
  Validation,
};

const isParticipantId = (s: string): s is T.ParticipantId =>
  (s.startsWith("user:") && s.length > 5) || (s.startsWith("agent:") && s.length > 6) || (s.startsWith("session:") && s.length > 8);

export const ParticipantId = z.string().refine(isParticipantId, {
  message: "expected user:<id>, agent:<profile>, or session:<id>",
}) satisfies Codec<T.ParticipantId>;

/** An id minted, or taken from where the kind is known (a route, a row, a tool's argument for it). */
function mint<K extends string>(_kind: K): (s: string) => T.Branded<K> {
  // oxlint-disable-next-line typescript/no-unsafe-type-assertion -- as branded: the caller says where the string came from
  return (s) => s as T.Branded<K>;
}
export const issueId = mint("IssueId");
export const sessionId = mint("SessionId");
export const noteId = mint("NoteId");
export const messageId = mint("MessageId");

/** JSON text read as x: a stored column, a file, a line. Not JSON, or JSON not of x's shape, fails the parse. */
export const jsonString = <A, I>(x: z.ZodType<A, I>): z.ZodType<A, string> =>
  z
    .string()
    .transform((text, ctx) => {
      try {
        return JSON.parse(text) as unknown;
      } catch (e) {
        ctx.addIssue({ code: "custom", message: `not JSON: ${e instanceof Error ? e.message : String(e)}` });
        return z.NEVER;
      }
    })
    .pipe(x);

export const Actor = z.discriminatedUnion("kind", [
  z.object({
    kind: z.literal("user"),
    id: z.string(),
    name: z.exactOptional(z.string()),
  }),
  z.object({
    kind: z.literal("agent"),
    id: z.string(),
    role: AgentRole,
    name: z.exactOptional(z.string()),
    forUser: z.exactOptional(z.boolean()),
  }),
  z.object({
    kind: z.literal("system"),
    id: z.string(),
    name: z.exactOptional(z.string()),
  }),
]) satisfies Codec<T.Actor>;

export const CompareMarkdownSegment = z.discriminatedUnion("kind", [
  z.object({ kind: z.literal("markdown"), text: z.string() }),
  z.object({ kind: z.literal("compare"), raw: z.string(), spec: CompareSpec }),
]) satisfies Codec<T.CompareMarkdownSegment>;

/** A string's length counted in code points, not UTF-16 units: an emoji is one character, as a person counts it.
 * Written into the JSON Schema a tool's model reads as minLength/maxLength, which count code points too (the bag's
 * minimum/maximum are what z.toJSONSchema reads for a string; a refine alone says nothing there). */
export const codePoints = (min: number, max: number) => {
  const check = z.refine<string>(
    (s) => {
      const n = [...s].length;
      return n >= min && n <= max;
    },
    { message: `between ${min} and ${max} characters` },
  );
  check._zod.onattach.push((schema) => {
    const bag: Record<string, unknown> = schema._zod.bag;
    bag["minimum"] = min;
    bag["maximum"] = max;
  });
  return check;
};

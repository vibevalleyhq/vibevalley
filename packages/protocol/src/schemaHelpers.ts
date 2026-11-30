// The schema pieces that are not a contract type's shape: `schema.gen.ts` holds every shape, generated from Rust.
import { z } from "zod";

import type { Codec } from "./codec";
import type { Branded, ParticipantId as ParticipantIdShape } from "./common/shapes";

const isParticipantId = (s: string): s is ParticipantIdShape =>
  (s.startsWith("user:") && s.length > 5) || (s.startsWith("agent:") && s.length > 6) || (s.startsWith("session:") && s.length > 8);

export const ParticipantId = z.string().refine(isParticipantId, {
  message: "expected user:<id>, agent:<profile>, or session:<id>",
}) satisfies Codec<ParticipantIdShape>;

/** An id minted, or taken from where the kind is known (a route, a row, a tool's argument for it). */
function mint<K extends string>(_kind: K): (s: string) => Branded<K> {
  // oxlint-disable-next-line typescript/no-unsafe-type-assertion -- as branded: the caller says where the string came from
  return (s) => s as Branded<K>;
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

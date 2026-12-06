import { t } from "@vibevalley/i18n";
import {
  type Agent,
  EVERYONE,
  DEFAULT_ORCHESTRATOR,
  type Issue,
  type IssueStatus,
  LOCAL_USER_PARTICIPANT,
  type Note,
  type Session,
  type SessionView,
} from "@vibevalley/protocol";

import { spelled } from "../../../infra/base/search";
import { sessionPhaseText } from "../views/presence";
const mentionOf: Record<string, string> = {
  [DEFAULT_ORCHESTRATOR]: t("web.channel.names.mention.orchestrator"),
  [LOCAL_USER_PARTICIPANT]: t("web.channel.names.mention.user"),
  [EVERYONE]: t("web.channel.names.mention.everyone"),
};

export interface Nameable {
  token: string;
  name: string;
  note: string;
  /** A command's words after it, as its menu row shows them (/issue 标题). */
  args?: string;
  session?: Session;
  /** An orchestrator's profile id. */
  orchestrator?: string;
  /** A teammate the user can name though no session of theirs works here. */
  teammate?: Agent;
  /** What the row shows in place of the token (a note's title, not its `[[note:…]]`). */
  label?: string;
  /** A `#` reference to an issue: its status for the row's dot. */
  issueStatus?: IssueStatus;
  /** A `#` reference to a note. */
  noteRef?: true;
  /** What the composer shows in place of a token nobody reads (`@沈括` for `@agent:ext-arch`); sent as the token. */
  shown?: string;
}

/** A name written into the draft as `shown` that goes out as `token`. */
export interface PickedName {
  readonly shown: string;
  readonly token: string;
}

/** The person-like rows (a session, an orchestrator, a teammate): their menu row and draft say the name, not the token. */
export const namesPerson = (n: Nameable): boolean => n.session !== undefined || n.orchestrator !== undefined || n.teammate !== undefined;

const mentionBoundary = /[\s\p{P}]/u;

/** The draft as sent: each picked `@名字` still written whole (followed by space, punctuation, or end) becomes its token. */
export function spelledOut(text: string, picked: readonly PickedName[]): string {
  let out = text;
  for (const p of picked) {
    if (!p.shown) continue;
    let from = 0;
    while (from <= out.length - p.shown.length) {
      const at = out.indexOf(p.shown, from);
      if (at < 0) break;
      const after = out[at + p.shown.length];
      if (after === undefined || mentionBoundary.test(after)) {
        out = `${out.slice(0, at)}${p.token}${out.slice(at + p.shown.length)}`;
        break;
      }
      from = at + 1;
    }
  }
  return out;
}

const menuMax = 6;

/** The place's orchestrator (here) is @the orchestrator, every other orchestrator its @<profile id>; everyone only when there is
 * more than one helper. Teammates with no session working come last, as `@agent:<id>` (the server's canonical participant),
 * marked as not here. */
export const nameables = (
  sessions: SessionView[],
  orchestrators: readonly Agent[],
  here: string,
  now: number,
  teammates: readonly Agent[] = [],
): Nameable[] => {
  const active = sessions.filter((h) => h.freeUser !== true && h.controller !== "channel");
  const working = new Set(active.map((h) => h.profile).filter((p): p is string => p !== undefined));
  return [
    ...active.filter((h) => h.role === "worker").map((h) => ({ token: `@${h.id}`, name: h.name, note: sessionPhaseText(h, now), session: h })),

    {
      token: mentionOf[DEFAULT_ORCHESTRATOR] ?? "@orchestrator",
      name: orchestrators.find((a) => a.id === here)?.name || t("web.base.orchestrator"),
      note: t("web.channel.names.orchestratorNote"),
      orchestrator: here,
    },
    ...orchestrators
      .filter((a) => a.id !== here)
      .map((a) => ({
        token: `@${a.id}`,
        name: a.name,
        note: a.duty || t("web.channel.names.orchestratorNote"),
        orchestrator: a.id,
        ...(a.name ? { shown: `@${a.name}` } : {}),
      })),
    ...(active.length > 1
      ? [{ token: mentionOf[EVERYONE] ?? "@everyone", name: t("web.channel.names.everyone"), note: t("web.channel.names.everyoneNote") }]
      : []),
    ...teammates
      .filter((a) => a.role === "worker" && !working.has(a.id))
      .map((a) => ({
        token: `@agent:${a.id}`,
        name: a.name,
        note: t("web.channel.names.teammateNote", { code: a.code }),
        teammate: a,
        ...(a.name ? { shown: `@${a.name}` } : {}),
      })),
  ];
};

/** An @ the caret can complete: not after a Latin letter, a digit, _ or @, so typing a@b.com offers no one (Chinese runs on without spaces). */
const typed = /(?<![\p{Script=Latin}\p{N}_@])@([\p{L}\p{N}_]*)$/u;

/** The @name being typed before the caret: where its @ is and what follows it. */
export function typedName(text: string, caret: number) {
  if (caret < 0 || caret > text.length) return undefined;
  const m = typed.exec(text.slice(0, caret));
  if (!m) return undefined;
  const query = m[1] ?? "";
  return { start: caret - query.length - 1, query };
}

export function offeredFor(all: Nameable[], query: string) {
  const q = query.toLowerCase();
  return all.filter((n) => n.token.slice(1).toLowerCase().startsWith(q) || spelled(n.name, q)).slice(0, menuMax);
}

export function insertName(text: string, caret: number, start: number, token: string) {
  const next = `${text.slice(0, start)}${token} ${text.slice(Math.min(Math.max(caret, start), text.length))}`;
  return { text: next, caret: start + token.length + 1 };
}

/** A `#` the caret can complete: not inside a word or after another # or &, so `a#b` and `&#38;` offer nothing. */
const typedHash = /(?<![\p{L}\p{N}_#&])#([\p{L}\p{N}_-]*)$/u;

/** The #reference being typed before the caret: where its # is and what follows it. */
export function typedRef(text: string, caret: number) {
  if (caret < 0 || caret > text.length) return undefined;
  const m = typedHash.exec(text.slice(0, caret));
  if (!m) return undefined;
  const query = m[1] ?? "";
  return { start: caret - query.length - 1, query };
}

/** Issues (`#12`) and notes (`[[note:id|title]]`) a typed `#query` can name: issues by number or title, notes by title. */
export function refsFor(issues: readonly Issue[], notes: readonly Note[], query: string): Nameable[] {
  const q = query.toLowerCase();
  const issueRows = issues
    .filter((i) => String(i.number).startsWith(q) || spelled(i.title, q))
    .map((i): Nameable => ({ token: `#${i.number}`, name: i.title, note: t(`shared.status.${i.status}`), issueStatus: i.status }));
  const noteRows = notes
    .filter((n) => q === "" || spelled(n.title, q))
    .map((n): Nameable => ({ token: `[[note:${n.id}|${n.title}]]`, label: n.title, name: n.title, note: t("web.channel.names.noteRef"), noteRef: true }));
  return [...issueRows.slice(0, menuMax - Math.min(2, noteRows.length)), ...noteRows].slice(0, menuMax);
}

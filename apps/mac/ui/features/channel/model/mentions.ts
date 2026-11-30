import { t } from "@vibevalley/i18n";
import { type Agent, EVERYONE, DEFAULT_ORCHESTRATOR, LOCAL_USER_PARTICIPANT, type Session, type SessionView } from "@vibevalley/protocol";

import { spelled } from "../../../infra/base/search";
import { phaseText } from "../views/presence";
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
}

const menuMax = 6;

/** The place's orchestrator (here) is @the orchestrator, every other orchestrator its @<profile id>; everyone only when there is
 * more than one helper. */
export const nameables = (sessions: SessionView[], orchestrators: readonly Agent[], here: string, now: number): Nameable[] => {
  const active = sessions.filter((h) => h.freeUser !== true);
  return [
    ...active.filter((h) => h.role === "worker").map((h) => ({ token: `@${h.id}`, name: h.name, note: phaseText(h, now), session: h })),
    {
      token: mentionOf[DEFAULT_ORCHESTRATOR] ?? "@orchestrator",
      name: orchestrators.find((a) => a.id === here)?.name || t("web.base.orchestrator"),
      note: t("web.channel.names.orchestratorNote"),
      orchestrator: here,
    },
    ...orchestrators
      .filter((a) => a.id !== here)
      .map((a) => ({ token: `@${a.id}`, name: a.name, note: a.duty || t("web.channel.names.orchestratorNote"), orchestrator: a.id })),
    ...(active.length > 1
      ? [{ token: mentionOf[EVERYONE] ?? "@everyone", name: t("web.channel.names.everyone"), note: t("web.channel.names.everyoneNote") }]
      : []),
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

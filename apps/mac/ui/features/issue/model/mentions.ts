import { t } from "@vibevalley/i18n";
import type { ActorRef, Agent } from "@vibevalley/protocol";

import { spelled } from "../../../infra/base/search";

export interface IssueMentionOption {
  readonly key: string;
  readonly token: string;
  readonly shown: string;
  readonly name: string;
  readonly note: string;
  readonly actor: ActorRef;
}

export interface PickedIssueMention {
  readonly shown: string;
  readonly token: string;
}

const MENU_MAX = 6;
const TYPED_MENTION = /(?<![\p{Script=Latin}\p{N}_@])@([\p{L}\p{N}_:-]*)$/u;
const MENTION_BOUNDARY = /[\s\p{P}]/u;

export function issueMentionOptions(agents: readonly Agent[]): IssueMentionOption[] {
  const userLabel = t("web.note.blocks.user");
  const out: IssueMentionOption[] = agents.map((a) => {
    const shown = a.name ? `@${a.name}` : `@${a.id}`;
    return {
      key: `agent:${a.id}`,
      token: `@agent:${a.id}`,
      shown,
      name: a.name || a.id,
      note: a.duty || a.code || a.id,
      actor: { kind: "agent", id: a.id },
    };
  });
  out.push({
    key: "user:self",
    token: "@user",
    shown: `@${userLabel}`,
    name: userLabel,
    note: "@user",
    actor: { kind: "user", id: "self" },
  });
  return out;
}

export function typedIssueMention(text: string, caret: number): { readonly start: number; readonly query: string } | undefined {
  if (caret < 0 || caret > text.length) return undefined;
  const match = TYPED_MENTION.exec(text.slice(0, caret));
  if (!match) return undefined;
  const query = match[1] ?? "";
  return { start: caret - query.length - 1, query };
}

export function filterIssueMentions(options: readonly IssueMentionOption[], query: string): readonly IssueMentionOption[] {
  const q = query.trim().toLowerCase();
  if (!q) return options.slice(0, MENU_MAX);
  return options
    .filter(
      (o) =>
        o.token.slice(1).toLowerCase().startsWith(q) ||
        (o.actor.kind === "agent" && o.actor.id.toLowerCase().startsWith(q)) ||
        spelled(o.name, q) ||
        o.note.toLowerCase().includes(q),
    )
    .slice(0, MENU_MAX);
}

export function insertIssueMention(text: string, caret: number, start: number, shown: string): { readonly text: string; readonly caret: number } {
  const clamped = Math.min(Math.max(caret, start), text.length);
  const next = `${text.slice(0, start)}${shown} ${text.slice(clamped)}`;
  return { text: next, caret: start + shown.length + 1 };
}

/** Rewrites picked `@Name` tokens back to canonical `@agent:<id>` / `@user` handles on send. */
export function expandPickedMentions(text: string, picked: readonly PickedIssueMention[]): string {
  let out = text;
  for (const item of picked) {
    if (!item.shown || item.shown === item.token) continue;
    let from = 0;
    while (from <= out.length - item.shown.length) {
      const idx = out.indexOf(item.shown, from);
      if (idx < 0) break;
      const after = out[idx + item.shown.length];
      if (after === undefined || MENTION_BOUNDARY.test(after)) {
        out = `${out.slice(0, idx)}${item.token}${out.slice(idx + item.shown.length)}`;
        from = idx + item.token.length;
      } else {
        from = idx + 1;
      }
    }
  }
  return out;
}

/** Replaces canonical `@agent:<id>` handles in rendered prose with human-readable `@Name` labels. */
export function formatCommentMentionsForDisplay(body: string, nameOf: (agentId: string) => string): string {
  return body.replace(/(?<![\p{Script=Latin}\p{N}_@])@agent:([\p{L}\p{N}_-]+)/gu, (_m, id: string) => `@${nameOf(id)}`);
}

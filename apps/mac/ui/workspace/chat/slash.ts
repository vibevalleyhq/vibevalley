import { t } from "@vibevalley/i18n";

import type { SessionSlashCommand } from "../chatSession";

/** What the chat does itself for a `/` command, instead of sending it to the agent. */
export type SlashAction = "compact" | "clear" | "model" | "plan";

export interface SlashItem {
  readonly name: string;
  readonly description: string;
  readonly argumentHint?: string | undefined;
  /** Set for the chat's own commands; the others are typed into the box and sent. */
  readonly action?: SlashAction | undefined;
}

const ACTIONS: readonly SlashAction[] = ["compact", "clear", "model", "plan"];

const actionDescription = (action: SlashAction): string => {
  switch (action) {
    case "compact":
      return t("web.shell.chat.slashCompact");
    case "clear":
      return t("web.shell.chat.slashClear");
    case "model":
      return t("web.shell.chat.slashModel");
    case "plan":
      return t("web.shell.chat.slashPlan");
  }
};

/** The `/word` being typed as the box's whole text, or undefined when the box holds anything else. */
export function slashQuery(draft: string): string | undefined {
  const match = /^\/(\S*)$/u.exec(draft);
  return match?.[1];
}

/** The chat's own commands first, then the session's (a session command named like one of ours is ours). */
export function slashItems(commands: readonly SessionSlashCommand[], query: string): readonly SlashItem[] {
  const own: SlashItem[] = ACTIONS.map((action) => ({ name: action, description: actionDescription(action), action }));
  const theirs: SlashItem[] = commands
    .filter((c) => !ACTIONS.some((a) => a === c.name))
    .map((c) => ({ name: c.name, description: c.description ?? "", argumentHint: c.argumentHint }));
  const needle = query.toLowerCase();
  const all = [...own, ...theirs];
  if (needle.length === 0) return all;
  const starts = all.filter((i) => i.name.toLowerCase().startsWith(needle));
  const contains = all.filter((i) => !i.name.toLowerCase().startsWith(needle) && i.name.toLowerCase().includes(needle));
  return [...starts, ...contains];
}

import { t } from "@vibevalley/i18n";

import type { IconName } from "../../design/icons";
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

/** Semantic built-in icon for slash commands and skills (shared by SlashMenu, Composer pills, and Feed bubbles). */
export function skillIconFor(rawName: string): IconName {
  const name = rawName.replace(/^\/+/u, "").toLowerCase();
  if (name === "compact") return "collapse";
  if (name === "clear") return "add";
  if (name === "model") return "bolt";
  if (name === "plan" || name.includes("plan") || name.includes("arch")) return "log";
  if (name.includes("pr") || name.includes("git") || name.includes("branch") || name.includes("commit")) return "branch";
  if (name.includes("accept") || name.includes("test") || name.includes("verify") || name.includes("check")) return "check";
  if (name.includes("image") || name.includes("media") || name.includes("design") || name.includes("ui") || name.includes("paper")) return "media";
  if (name.includes("voice") || name.includes("audio") || name.includes("speech")) return "record";
  if (name.includes("search") || name.includes("research") || name.includes("find")) return "search";
  if (name.includes("swarm") || name.includes("team")) return "agents";
  if (name.includes("term") || name.includes("shell") || name.includes("cli")) return "terminal";
  if (name.includes("web") || name.includes("browser")) return "web";
  if (name.includes("mcp") || name.includes("plug")) return "plug";
  if (name.includes("doc") || name.includes("note") || name.includes("learn")) return "notes";
  if (name.includes("fix") || name.includes("debug") || name.includes("boost")) return "bolt";
  return "idea";
}

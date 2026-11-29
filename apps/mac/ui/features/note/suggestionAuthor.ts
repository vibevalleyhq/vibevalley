import { t } from "@vibevalley/i18n";
import type { Agent } from "@vibevalley/protocol";

/** Display name for a suggestion's raw Loro origin (`user`, `self`, `agent:<id>`, `session:<id>:turn:<n>`). */
export function suggestionAuthorName(author: string, agents: readonly Agent[]): string {
  const raw = author.trim();
  if (raw === "" || raw === "user" || raw === "self") return t("web.note.suggestions.you");
  if (raw.startsWith("agent:")) {
    const id = raw.slice("agent:".length);
    return agents.find((a) => a.id === id)?.name ?? id;
  }
  if (raw.startsWith("session:")) return t("web.note.suggestions.agentSession");
  return raw;
}

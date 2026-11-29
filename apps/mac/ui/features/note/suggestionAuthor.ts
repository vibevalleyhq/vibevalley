import { t } from "@vibevalley/i18n";
import { localUserParticipant, type Agent } from "@vibevalley/protocol";

/** Whether a suggestion's raw Loro origin is the person at this workbench (`user`, `self`, or the local participant `user:self`). */
export function isOwnSuggestionAuthor(author: string): boolean {
  const raw = author.trim();
  return raw === "" || raw === "user" || raw === "self" || raw === localUserParticipant;
}

/** Display name for a suggestion's raw Loro origin (`user`, `self`, `agent:<id>`, `session:<id>:turn:<n>`). */
export function suggestionAuthorName(author: string, agents: readonly Agent[]): string {
  const raw = author.trim();
  if (isOwnSuggestionAuthor(raw)) return t("web.note.suggestions.you");
  if (raw.startsWith("agent:")) {
    const id = raw.slice("agent:".length);
    return agents.find((a) => a.id === id)?.name ?? id;
  }
  if (raw.startsWith("session:")) return t("web.note.suggestions.agentSession");
  return raw;
}

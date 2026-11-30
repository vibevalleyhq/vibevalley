import { t } from "@vibevalley/i18n";
import { LOCAL_USER_PARTICIPANT, type Agent } from "@vibevalley/protocol";

export function isOwnSuggestionAuthor(author: string): boolean {
  const raw = author.trim();
  return raw === "" || raw === "user" || raw === "self" || raw === LOCAL_USER_PARTICIPANT;
}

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

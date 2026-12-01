import type { Issue } from "@vibevalley/protocol";

import { coreBridge } from "../../../../infra/rich";

export type WikilinkMode = "wikilink" | "embed" | "issue";

interface WikilinkTrigger {
  readonly mode: WikilinkMode;
  readonly query: string;
  readonly startIndex: number;
}

export function detectWikilinkTrigger(text: string, caretOffset?: number): WikilinkTrigger | undefined {
  const head = caretOffset !== undefined ? text.slice(0, Math.max(0, Math.min(text.length, caretOffset))) : text;
  const embed = /!\[\[([^[\]]*)$/u.exec(head);
  if (embed) {
    return { mode: "embed", query: embed[1] ?? "", startIndex: embed.index };
  }
  const wiki = /\[\[([^[\]]*)$/u.exec(head);
  if (wiki) {
    return { mode: "wikilink", query: wiki[1] ?? "", startIndex: wiki.index };
  }
  const issue = /(?:^|[\s([,:;])#([a-zA-Z0-9_-]*)$/u.exec(head);
  if (issue) {
    const hashOffset = issue[0].lastIndexOf("#");
    return { mode: "issue", query: issue[1] ?? "", startIndex: issue.index + hashOffset };
  }
  return undefined;
}

export function formatWikilinkToken(kind: "note" | "issue", id: string, label: string, embed = false): string {
  const cleanLabel = label.replaceAll("|", "/").replaceAll("]]", "").trim();
  const prefix = embed ? "![[" : "[[";
  return cleanLabel ? `${prefix}${kind}:${id}|${cleanLabel}]]` : `${prefix}${kind}:${id}]]`;
}

/**
 * The issue `raw` names (`i12`, `12`, `#12`), read by the server's `IssueRef::parse` through `VvCore`. Without
 * `VvCore` (headless `nsh test`) only an exact id matches.
 */
export function resolveIssueRef(issues: readonly Issue[], raw: string): Issue | undefined {
  const bridge = coreBridge();
  const ref = bridge?.parseIssueRef ? bridge.parseIssueRef(raw) : { id: raw };
  if (!ref) return undefined;
  return issues.find((i) => i.id === ref.id || (ref.number !== undefined && i.number === ref.number));
}

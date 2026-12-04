import { type DocBlock, NOTE_TYPE_SPECS, type NoteType } from "@vibevalley/protocol";

import { coreBridge } from "../../infra/rich";

export function noteSuffixOf(n: { readonly noteType: NoteType }): string {
  return NOTE_TYPE_SPECS[n.noteType].exportSuffix;
}

interface DocDocumentPayload {
  readonly version: 1;
  readonly blocks: readonly DocBlock[];
}

/** Converts Markdown text into a canonical `structure/doc.json` payload via Rust `VvCore` (with a minimal prose fallback for headless `nsh test`). */
export function buildDocFromMarkdown(title: string, markdown: string, opts?: { readonly fallbackTitle?: boolean }): DocDocumentPayload {
  const native = coreBridge()?.markdownToBlocks?.(markdown);
  let blocks: DocBlock[] = [];
  if (native !== undefined) {
    blocks = native;
  } else {
    const trimmed = markdown.trim();
    if (trimmed.length > 0) {
      blocks = [{ id: "b1", type: "prose", text: trimmed }];
    }
  }

  if (blocks.length === 0 && opts?.fallbackTitle !== false) {
    blocks = [
      { id: "b1", type: "heading", level: 1, text: title.trim() || "Untitled" },
      { id: "b2", type: "prose", text: "" },
    ];
  }

  return { version: 1, blocks };
}

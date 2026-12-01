import type { DocBlock } from "@vibevalley/protocol";

import { coreBridge, wikilinkSegments } from "../../../../infra/rich";
import { isValidHashIssueBoundary } from "../richInlineCodec";
import { cloneBlockWithFreshIds } from "./blockTree";
import { createDefaultBlock } from "./slashCommands";

interface MarkdownRuleResult {
  readonly block: DocBlock;
}

/** Matches Notion-style Markdown prefix shortcuts in a `prose` block. */
export function matchMarkdownInputRule(text: string, blockId: string, onEnter = false): MarkdownRuleResult | undefined {
  if (/^###\s(.*)$/u.test(text)) {
    const m = /^###\s(.*)$/u.exec(text);
    return { block: { id: blockId, type: "heading", level: 3, text: m?.[1] ?? "" } };
  }
  if (/^##\s(.*)$/u.test(text)) {
    const m = /^##\s(.*)$/u.exec(text);
    return { block: { id: blockId, type: "heading", level: 2, text: m?.[1] ?? "" } };
  }
  if (/^#\s(.*)$/u.test(text)) {
    const m = /^#\s(.*)$/u.exec(text);
    return { block: { id: blockId, type: "heading", level: 1, text: m?.[1] ?? "" } };
  }
  if (/^-\s\[x\]\s(.*)$/iu.test(text)) {
    const m = /^-\s\[x\]\s(.*)$/iu.exec(text);
    return { block: { id: blockId, type: "todo", checked: true, text: m?.[1] ?? "" } };
  }
  if (/^(?:-\s)?\[\s?\]\s(.*)$/u.test(text)) {
    const m = /^(?:-\s)?\[\s?\]\s(.*)$/u.exec(text);
    return { block: { id: blockId, type: "todo", checked: false, text: m?.[1] ?? "" } };
  }
  if (/^[-*]\s(.*)$/u.test(text)) {
    const m = /^[-*]\s(.*)$/u.exec(text);
    return { block: { id: blockId, type: "bulleted", text: m?.[1] ?? "" } };
  }
  if (/^1\.\s(.*)$/u.test(text)) {
    const m = /^1\.\s(.*)$/u.exec(text);
    return { block: { id: blockId, type: "numbered", text: m?.[1] ?? "" } };
  }
  if (/^>\s(.*)$/u.test(text)) {
    const m = /^>\s(.*)$/u.exec(text);
    return { block: { id: blockId, type: "quote", text: m?.[1] ?? "" } };
  }
  if (text === "---" || text === "***") {
    return { block: { id: blockId, type: "divider" } };
  }
  if (text === "$$" || text === "$$ ") {
    return { block: { id: blockId, type: "math", expression: "", display: true } };
  }
  const fenceMatch = onEnter ? /^```([a-zA-Z0-9_-]*)$/u.exec(text.trim()) : /^```([a-zA-Z0-9_-]*)\s$/u.exec(text);
  if (fenceMatch || text === "```") {
    const lang = (fenceMatch?.[1] ?? "").trim();
    if (lang.toLowerCase() === "mermaid") {
      return { block: { id: blockId, type: "diagram", source: "flowchart LR\n  A --> B" } };
    }
    if (lang.toLowerCase() === "svg-artifact" || lang.toLowerCase() === "svgartifact") {
      return { block: createDefaultBlock("svgArtifact", { id: blockId }) };
    }
    if (lang.toLowerCase() === "dolly") {
      return { block: createDefaultBlock("motionScene", { id: blockId }) };
    }
    if (lang.toLowerCase() === "embed") {
      return { block: createDefaultBlock("embed", { id: blockId }) };
    }
    return { block: { id: blockId, type: "code", language: lang || "plaintext", code: "" } };
  }
  return undefined;
}

interface SlashTrigger {
  readonly query: string;
  readonly triggerIndex: number;
}

export function detectSlashTrigger(text: string, caretOffset?: number): SlashTrigger | undefined {
  const head = caretOffset !== undefined ? text.slice(0, Math.max(0, Math.min(text.length, caretOffset))) : text;
  const m = /(?:^|\s)\/([^\s/]*)$/u.exec(head);
  if (!m) return undefined;
  const full = m[0];
  const slashOffset = full.indexOf("/");
  return {
    query: m[1] ?? "",
    triggerIndex: m.index + slashOffset,
  };
}

export function stripSlashTrigger(text: string, triggerIndex: number, endIndex?: number): string {
  const before = text.slice(0, triggerIndex);
  if (endIndex === undefined || endIndex >= text.length) {
    return before.trimEnd();
  }
  const after = text.slice(Math.max(triggerIndex, endIndex));
  if (after.length === 0) return before.trimEnd();
  if (before.endsWith(" ") && after.startsWith(" ")) {
    return `${before.slice(0, -1)}${after}`;
  }
  return `${before}${after}`.trim();
}

export type InlineSegment =
  | { readonly kind: "text"; readonly value: string }
  | { readonly kind: "note"; readonly id: string; readonly label: string; readonly embed: boolean }
  | { readonly kind: "issue"; readonly id: string; readonly label: string; readonly embed: boolean }
  | { readonly kind: "issueNumber"; readonly number: number };

export type InlineStyleKind = "plain" | "bold" | "italic" | "code" | "strike";

interface InlineStyleRun {
  readonly kind: InlineStyleKind;
  readonly value: string;
}

const INLINE_HASH_ISSUE_RE = /(?:^|[\s([,:;/，。、；：！？（【「『《])#(\d+)(?![a-zA-Z0-9_])/gu;
const INLINE_MARKDOWN_RE = /(\*\*([^*\n]+?)\*\*)|(`([^`\n]+?)`)|(~~([^~\n]+?)~~)|(\*([^*\n]+?)\*)/gu;

export function parseInlineMarkdownRuns(text: string): readonly InlineStyleRun[] {
  if (!text) return [];
  const out: InlineStyleRun[] = [];
  let cursor = 0;
  INLINE_MARKDOWN_RE.lastIndex = 0;
  for (;;) {
    const m = INLINE_MARKDOWN_RE.exec(text);
    if (!m) break;
    if (m.index > cursor) {
      out.push({ kind: "plain", value: text.slice(cursor, m.index) });
    }
    if (m[2] !== undefined) {
      out.push({ kind: "bold", value: m[2] });
    } else if (m[4] !== undefined) {
      out.push({ kind: "code", value: m[4] });
    } else if (m[6] !== undefined) {
      out.push({ kind: "strike", value: m[6] });
    } else if (m[8] !== undefined) {
      out.push({ kind: "italic", value: m[8] });
    }
    cursor = m.index + m[0].length;
  }
  if (cursor < text.length) {
    out.push({ kind: "plain", value: text.slice(cursor) });
  }
  return out;
}

function appendInlineTextSegment(out: InlineSegment[], value: string): void {
  if (!value) return;
  const prev = out.at(-1);
  if (prev?.kind === "text") {
    out[out.length - 1] = { kind: "text", value: `${prev.value}${value}` };
    return;
  }
  out.push({ kind: "text", value });
}

function appendHashIssueSegments(out: InlineSegment[], fullText: string, chunk: string, baseOffset: number): void {
  let cursor = 0;
  INLINE_HASH_ISSUE_RE.lastIndex = 0;
  for (;;) {
    const m = INLINE_HASH_ISSUE_RE.exec(chunk);
    if (!m) break;
    const digits = m[1];
    if (digits === undefined) continue;
    const hashPos = m[0].lastIndexOf("#");
    const tokenStart = m.index + hashPos;
    if (!isValidHashIssueBoundary(fullText.slice(0, baseOffset + tokenStart), true)) {
      continue;
    }
    if (tokenStart > cursor) {
      appendInlineTextSegment(out, chunk.slice(cursor, tokenStart));
    }
    out.push({ kind: "issueNumber", number: Number.parseInt(digits, 10) });
    cursor = tokenStart + 1 + digits.length;
  }
  if (cursor < chunk.length) {
    appendInlineTextSegment(out, chunk.slice(cursor));
  }
}

export function parseInlineLinkSegments(text: string): readonly InlineSegment[] {
  if (!text) return [];
  const out: InlineSegment[] = [];
  let offset = 0;
  for (const seg of wikilinkSegments(text)) {
    if (seg.kind === "text") {
      appendHashIssueSegments(out, text, seg.text, offset);
      offset += seg.text.length;
      continue;
    }
    offset += seg.raw.length;
    if (seg.link?.kind === "note") {
      out.push({ kind: "note", id: seg.link.id, label: seg.alias || seg.link.id, embed: seg.embed });
    } else if (seg.link?.kind === "issue") {
      out.push({ kind: "issue", id: seg.link.id, label: seg.alias || `#${seg.link.id}`, embed: seg.embed });
    } else if (/^#\d+$/u.test(seg.target)) {
      out.push({ kind: "issueNumber", number: Number.parseInt(seg.target.slice(1), 10) });
    } else {
      appendInlineTextSegment(out, seg.raw);
    }
  }
  return out;
}

function estimateCharAdvancePx(ch: string): number {
  const cp = ch.codePointAt(0) ?? 0;
  if (cp >= 0x2e80) return 14;
  return 7.6;
}

/**
 * Estimates a UTF-16 caret offset in `text` when pressing an unfocused `<InlineRichText>` view.
 * Accounts for `[[note:...]]` / `[[issue:...]]` pills whose raw syntax is wider than their rendered pill.
 */
export function estimateInlineRichTextOffset(
  text: string,
  relX: number,
  relY: number,
  contentWidth: number,
  notesById?: ReadonlyMap<string, string>,
  lineHeight = 24,
): number {
  if (!text) return 0;
  const maxWidth = Math.max(120, contentWidth - 8);
  const targetX = Math.max(0, relX - 4);
  const targetLine = Math.max(0, Math.floor(Math.max(0, relY) / Math.max(12, lineHeight)));

  interface VisualAtom {
    readonly rawStart: number;
    readonly rawEnd: number;
    readonly widthPx: number;
    readonly isNewline: boolean;
  }

  const atoms: VisualAtom[] = [];
  const pushPlainRange = (start: number, end: number) => {
    for (let i = start; i < end; i++) {
      const ch = text[i] ?? " ";
      if (ch === "\n") {
        atoms.push({ rawStart: i, rawEnd: i + 1, widthPx: 0, isNewline: true });
      } else {
        atoms.push({ rawStart: i, rawEnd: i + 1, widthPx: estimateCharAdvancePx(ch), isNewline: false });
      }
    }
  };

  let offset = 0;
  for (const seg of wikilinkSegments(text)) {
    if (seg.kind === "text") {
      let cursor = 0;
      INLINE_HASH_ISSUE_RE.lastIndex = 0;
      for (;;) {
        const m = INLINE_HASH_ISSUE_RE.exec(seg.text);
        if (!m) break;
        const digits = m[1];
        if (digits === undefined) continue;
        const hashOffset = m[0].lastIndexOf("#");
        const tokenStart = m.index + hashOffset;
        if (!isValidHashIssueBoundary(text.slice(0, offset + tokenStart), true)) {
          continue;
        }
        if (tokenStart > cursor) pushPlainRange(offset + cursor, offset + tokenStart);
        const tokenEnd = tokenStart + 1 + digits.length;
        const pillWidth = 22 + (digits.length + 1) * 7.2;
        atoms.push({ rawStart: offset + tokenStart, rawEnd: offset + tokenEnd, widthPx: pillWidth, isNewline: false });
        cursor = tokenEnd;
      }
      if (cursor < seg.text.length) pushPlainRange(offset + cursor, offset + seg.text.length);
      offset += seg.text.length;
      continue;
    }
    const rawStart = offset;
    const rawEnd = offset + seg.raw.length;
    offset = rawEnd;
    if (seg.link?.kind === "note" || seg.link?.kind === "issue") {
      const displayLabel = seg.alias || (seg.link.kind === "note" ? (notesById?.get(seg.link.id) ?? seg.link.id) : `#${seg.link.id}`);
      let pillTextWidth = 24;
      for (const ch of displayLabel) pillTextWidth += estimateCharAdvancePx(ch) * 0.88;
      atoms.push({ rawStart, rawEnd, widthPx: pillTextWidth, isNewline: false });
    } else if (/^#\d+$/u.test(seg.target)) {
      const pillWidth = 22 + seg.target.length * 7.2;
      atoms.push({ rawStart, rawEnd, widthPx: pillWidth, isNewline: false });
    } else {
      pushPlainRange(rawStart, rawEnd);
    }
  }

  const lines: VisualAtom[][] = [[]];
  let lineWidth = 0;
  for (const atom of atoms) {
    if (atom.isNewline) {
      lines.push([]);
      lineWidth = 0;
      continue;
    }
    const currentLine = lines[lines.length - 1];
    if (currentLine.length > 0 && lineWidth + atom.widthPx > maxWidth) {
      lines.push([atom]);
      lineWidth = atom.widthPx;
    } else {
      currentLine.push(atom);
      lineWidth += atom.widthPx;
    }
  }

  const chosenIdx = Math.min(lines.length - 1, targetLine);
  const chosenLine = lines[chosenIdx] ?? [];
  if (chosenLine.length === 0) {
    const prevLine = chosenIdx > 0 ? lines[chosenIdx - 1] : undefined;
    return prevLine && prevLine.length > 0 ? prevLine[prevLine.length - 1].rawEnd : 0;
  }

  let xAcc = 0;
  for (const atom of chosenLine) {
    const mid = xAcc + atom.widthPx / 2;
    if (targetX <= mid) return atom.rawStart;
    xAcc += atom.widthPx;
  }
  return chosenLine[chosenLine.length - 1].rawEnd;
}

export function computeFormatBarPlacement(opts: {
  readonly caretLocalY: number;
  readonly gapFromPrevBlockBottom: number;
  readonly barHeight?: number;
  readonly safeGap?: number;
}): "top" | "bottom" {
  // Below, the bar covers the next line the reader is on; overlapping the previous block's whitespace costs less, so only a cramped first line (under half a bar) puts it below.
  const barHeight = opts.barHeight ?? 34;
  const availableAbove = opts.gapFromPrevBlockBottom + opts.caretLocalY;
  return availableAbove >= Math.ceil(barHeight / 2) - 1 ? "top" : "bottom";
}

/** `blocks` as Markdown, rendered by Rust `blocks_to_markdown`; "" where the native module is missing. */
export function blocksToMarkdown(blocks: readonly DocBlock[]): string {
  return coreBridge()?.blocksToMarkdown?.([...blocks]) ?? "";
}

/** Pasted Markdown as doc blocks parsed by Rust `markdown_to_blocks`, each with a fresh editor id. */
export function parseMarkdownToBlocks(md: string): DocBlock[] {
  return (coreBridge()?.markdownToBlocks?.(md) ?? []).map(cloneBlockWithFreshIds);
}

export function shouldAutoSplitPasteMarkdown(text: string): boolean {
  const normalized = text.replace(/\r\n/gu, "\n").trim();
  if (!normalized) return false;
  if (!normalized.includes("\n")) {
    return /^#{1,3}\s+|^```|^\$\$|^:::\s*columns\b/u.test(normalized);
  }
  if (/\n\s*\n/u.test(normalized)) return true;
  const lines = normalized.split("\n");
  return lines.some((l) => /^(?:#{1,3}\s+|```|\$\$|:::\s*columns|[-*]\s+|1\.\s+|-\s+\[[ xX]\]\s+|>\s+|---$|\*\*\*$|\|.+\|)/u.test(l.trim()));
}

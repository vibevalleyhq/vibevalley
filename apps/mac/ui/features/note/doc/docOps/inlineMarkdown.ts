import type { DocBlock } from "@vibevalley/protocol";

import { coreBridge, wikilinkSegments } from "../../../../infra/rich";
import { isValidHashIssueBoundary, parseDocInlineSpans } from "../richInlineCodec";
import { cloneBlockWithFreshIds, requireDocCore } from "./blockTree";
import { type BlockType, createDefaultBlock } from "./slashCommands";

interface MarkdownRuleResult {
  readonly block: DocBlock;
}

/** Matches Notion-style Markdown prefix shortcuts in a `prose` block via Rust `VvCore`. */
export function matchMarkdownInputRule(text: string, blockId: string, onEnter = false): MarkdownRuleResult | undefined {
  const res = requireDocCore("docMatchMarkdownRule")(text, blockId, onEnter);
  if (!res) return undefined;
  if (res.block) return { block: res.block };
  if (res.defaultType === "svgArtifact" || res.defaultType === "motionScene" || res.defaultType === "embed") {
    return { block: createDefaultBlock(res.defaultType satisfies BlockType, { id: blockId }) };
  }
  return undefined;
}

interface SlashTrigger {
  readonly query: string;
  readonly triggerIndex: number;
}

export function detectSlashTrigger(text: string, caretOffset?: number): SlashTrigger | undefined {
  return requireDocCore("docDetectSlashTrigger")(text, caretOffset ?? null) ?? undefined;
}

export function stripSlashTrigger(text: string, triggerIndex: number, endIndex?: number): string {
  return requireDocCore("docStripSlashTrigger")(text, triggerIndex, endIndex ?? null);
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

/** Parses inline Markdown text into flat style runs via Rust `VvCore.parseInlineSpans` (with headless fallback). */
export function parseInlineMarkdownRuns(text: string): readonly InlineStyleRun[] {
  if (!text) return [];
  const out: InlineStyleRun[] = [];
  const push = (kind: InlineStyleKind, value: string) => {
    if (!value) return;
    const prev = out.at(-1);
    if (prev?.kind === kind) {
      out[out.length - 1] = { kind, value: `${prev.value}${value}` };
      return;
    }
    out.push({ kind, value });
  };

  for (const span of parseDocInlineSpans(text)) {
    if (span.kind === "hardBreak") {
      push("plain", "\n");
      continue;
    }
    const value = span.kind === "ref" ? (span.target?.raw ?? "") : (span.text ?? "");
    if (!value) continue;
    const kinds = new Set(span.marks.map((m) => m.kind));
    const kind: InlineStyleKind = kinds.has("code")
      ? "code"
      : kinds.has("bold")
        ? "bold"
        : kinds.has("strike")
          ? "strike"
          : kinds.has("italic")
            ? "italic"
            : "plain";
    push(kind, value);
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

/** Splits inline text into plain-text segments and entity reference tokens via Rust `VvCore.parseInlineSpans`. */
export function parseInlineLinkSegments(text: string): readonly InlineSegment[] {
  if (!text) return [];
  const out: InlineSegment[] = [];
  for (const span of parseDocInlineSpans(text)) {
    if (span.kind === "hardBreak") {
      appendInlineTextSegment(out, "\n");
      continue;
    }
    if (span.kind === "ref" && span.target != null) {
      const t = span.target;
      if (t.kind === "note") {
        out.push({ kind: "note", id: t.id, label: t.label || t.id, embed: t.embed });
      } else if (t.kind === "issue") {
        out.push({ kind: "issue", id: t.id, label: t.label || `#${t.id}`, embed: t.embed });
      } else if (t.kind === "issueNumber") {
        out.push({ kind: "issueNumber", number: Number.parseInt(t.id, 10) });
      } else {
        appendInlineTextSegment(out, t.raw);
      }
      continue;
    }
    if (span.kind === "text" && typeof span.text === "string" && span.text.length > 0) {
      appendInlineTextSegment(out, span.text);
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

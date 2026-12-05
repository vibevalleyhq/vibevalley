import type { RichMarkJSON, RichNodeJSON } from "nsh/base";

import { parseInlineSpans, type VvInlineMark, type VvInlineSpan } from "../../../infra/rich";

export type VvRefKind = "note" | "issue" | "issueNumber";

export interface VvRefAttrs {
  readonly kind: VvRefKind;
  readonly id: string;
  readonly label: string;
  readonly embed?: boolean;
  readonly raw?: string;
}

// Unicode code points for ASCII + CJK boundary punctuation (avoids literal CJK strings in UI source).
const HASH_BOUNDARY_CODES = new Set([
  0x28,
  0x5b,
  0x2c,
  0x3a,
  0x3b, // ( [ , : ;
  0xff0c,
  0x3002,
  0x3001,
  0xff1b,
  0xff1a,
  0xff01,
  0xff1f,
  0xff08,
  0x3010,
  0x300c,
  0x300e,
  0x300a,
]);

function isWhitespaceChar(ch: string): boolean {
  return ch.trim().length === 0;
}

function isAsciiDigit(ch: string): boolean {
  const code = ch.charCodeAt(0);
  return code >= 48 && code <= 57;
}

/** Matches Rust `vibevalley_rich::inline_spans::is_valid_hash_issue_boundary`. */
export function isValidHashIssueBoundary(beforeSlice: string, allowAtZero: boolean): boolean {
  let end = beforeSlice.length;
  while (end > 0 && (beforeSlice[end - 1] === "*" || beforeSlice[end - 1] === "~")) {
    end -= 1;
  }
  if (end === 0) return allowAtZero;
  const trimmed = beforeSlice.slice(0, end);
  const prev = trimmed[trimmed.length - 1] ?? "";
  if (prev === "/") {
    let i = trimmed.length - 2;
    let digits = 0;
    while (i >= 0 && isAsciiDigit(trimmed[i] ?? "")) {
      digits += 1;
      i -= 1;
    }
    return digits > 0 && i >= 0 && trimmed[i] === "#";
  }
  return isWhitespaceChar(prev) || HASH_BOUNDARY_CODES.has(prev.charCodeAt(0));
}

function markOrderOf(markType: string): number {
  switch (markType) {
    case "link":
      return 0;
    case "bold":
      return 1;
    case "strike":
      return 2;
    case "italic":
      return 3;
    case "code":
      return 4;
    default:
      return 99;
  }
}

function formatVvRefRaw(attrs: Partial<VvRefAttrs>): string {
  if (typeof attrs.raw === "string" && attrs.raw.length > 0) {
    return attrs.raw;
  }
  const kind = attrs.kind === "note" || attrs.kind === "issue" || attrs.kind === "issueNumber" ? attrs.kind : "issue";
  const id = attrs.id ?? "";
  if (kind === "issueNumber") {
    return `#${id.replace(/^#/u, "")}`;
  }
  const prefix = attrs.embed === true ? "!" : "";
  const label = typeof attrs.label === "string" ? attrs.label.trim() : "";
  const defaultLabel = kind === "issue" ? `#${id}` : id;
  if (label && label !== defaultLabel) {
    return `${prefix}[[${kind}:${id}|${label}]]`;
  }
  return `${prefix}[[${kind}:${id}]]`;
}

export function createVvRefNode(attrs: VvRefAttrs, marks?: readonly RichMarkJSON[]): RichNodeJSON {
  const raw = formatVvRefRaw(attrs);
  const node: RichNodeJSON = {
    type: "vvRef",
    attrs: {
      kind: attrs.kind,
      id: attrs.id,
      label: attrs.label,
      embed: Boolean(attrs.embed),
      raw,
    },
  };
  if (marks && marks.length > 0) {
    node.marks = marks.map((m) => (m.attrs ? { type: m.type, attrs: { ...m.attrs } } : { type: m.type }));
  }
  return node;
}

function cloneMarks(marks: readonly RichMarkJSON[]): RichMarkJSON[] | undefined {
  if (marks.length === 0) return undefined;
  return marks.map((m) => (m.attrs ? { type: m.type, attrs: { ...m.attrs } } : { type: m.type }));
}

function appendPlainText(out: RichNodeJSON[], text: string, marks: readonly RichMarkJSON[]): void {
  if (!text) return;
  const cloned = cloneMarks(marks);
  const prev = out.at(-1);
  if (prev !== undefined && prev.type === "text" && typeof prev.text === "string" && marksEqual(prev.marks, cloned)) {
    prev.text = `${prev.text}${text}`;
    return;
  }
  const node: RichNodeJSON = { type: "text", text };
  if (cloned) node.marks = cloned;
  out.push(node);
}

function markKey(m: RichMarkJSON): string {
  if (m.type === "link") {
    const href = typeof m.attrs?.href === "string" ? m.attrs.href : "";
    return `link:${href}`;
  }
  return m.type;
}

function sortMarks(marks: readonly RichMarkJSON[] | undefined): RichMarkJSON[] {
  if (!marks || marks.length === 0) return [];
  const seen = new Set<string>();
  const unique: RichMarkJSON[] = [];
  for (const m of marks) {
    const key = markKey(m);
    if (seen.has(key)) continue;
    seen.add(key);
    unique.push(m);
  }
  unique.sort((a, b) => {
    const oa = markOrderOf(a.type);
    const ob = markOrderOf(b.type);
    if (oa !== ob) return oa - ob;
    return markKey(a).localeCompare(markKey(b));
  });
  return unique;
}

function marksEqual(a: readonly RichMarkJSON[] | undefined, b: readonly RichMarkJSON[] | undefined): boolean {
  const sa = sortMarks(a);
  const sb = sortMarks(b);
  if (sa.length !== sb.length) return false;
  for (let i = 0; i < sa.length; i++) {
    if (markKey(sa[i]) !== markKey(sb[i])) return false;
  }
  return true;
}

/** Parses inline Markdown into structured `VvInlineSpan`s via native Rust `VvCore.parseInlineSpans`. */
export function parseDocInlineSpans(text: string): readonly VvInlineSpan[] {
  if (!text) return [];
  return parseInlineSpans(text) ?? [{ kind: "text", text, marks: [] }];
}

function vvMarksToRichMarks(marks: readonly VvInlineMark[]): RichMarkJSON[] {
  const out: RichMarkJSON[] = [];
  for (const m of marks) {
    if (m.kind === "link") {
      out.push({ type: "link", attrs: { href: m.href ?? "" } });
    } else if (m.kind === "bold" || m.kind === "italic" || m.kind === "strike" || m.kind === "code") {
      out.push({ type: m.kind });
    }
  }
  return out;
}

function inlineSpansToRichNodes(spans: readonly VvInlineSpan[]): RichNodeJSON[] {
  const out: RichNodeJSON[] = [];
  for (const span of spans) {
    if (span.kind === "hardBreak") {
      out.push({ type: "hardBreak" });
      continue;
    }
    const marks = vvMarksToRichMarks(span.marks);
    if (span.kind === "ref" && span.target != null) {
      const t = span.target;
      if (t.kind === "note" || t.kind === "issue" || t.kind === "issueNumber") {
        out.push(
          createVvRefNode(
            {
              kind: t.kind,
              id: t.id,
              label: t.label,
              embed: t.embed,
              raw: t.raw,
            },
            marks,
          ),
        );
      } else {
        appendPlainText(out, t.raw, marks);
      }
      continue;
    }
    if (span.kind === "text" && typeof span.text === "string" && span.text.length > 0) {
      appendPlainText(out, span.text, marks);
    }
  }
  return out;
}

export function markdownToRichNodes(text: string): RichNodeJSON[] {
  if (!text) return [];
  return inlineSpansToRichNodes(parseDocInlineSpans(text));
}

/**
 * Fills each reference's `display` attribute, the text the editor draws for it natively (`renderText`).
 * It is derived for display only and never serialized: `richDocToMarkdown` writes a reference from `raw`.
 */
export function labelVvRefs(node: RichNodeJSON, displayOf: (attrs: Partial<VvRefAttrs>) => string): RichNodeJSON {
  if (node.type === "vvRef") {
    const attrs = (node.attrs ?? {}) as Partial<VvRefAttrs>;
    return { ...node, attrs: { ...node.attrs, display: displayOf(attrs) } };
  }
  if (node.content === undefined) return node;
  return { ...node, content: node.content.map((child) => labelVvRefs(child, displayOf)) };
}

export function markdownToRichDoc(text: string): RichNodeJSON {
  const content = markdownToRichNodes(text);
  return {
    type: "doc",
    content: [content.length > 0 ? { type: "paragraph", content } : { type: "paragraph" }],
  };
}

function openDelimiter(m: RichMarkJSON): string {
  switch (m.type) {
    case "link":
      return "[";
    case "bold":
      return "**";
    case "strike":
      return "~~";
    case "italic":
      return "*";
    case "code":
      return "`";
    default:
      return "";
  }
}

function closeDelimiter(m: RichMarkJSON): string {
  switch (m.type) {
    case "link": {
      const href = typeof m.attrs?.href === "string" ? m.attrs.href : "";
      return `](${href})`;
    }
    case "bold":
      return "**";
    case "strike":
      return "~~";
    case "italic":
      return "*";
    case "code":
      return "`";
    default:
      return "";
  }
}

function writeCodeSpanMarkdown(code: string): string {
  let maxRun = 0;
  let cur = 0;
  for (let i = 0; i < code.length; i++) {
    if (code[i] === "`") {
      cur += 1;
      if (cur > maxRun) maxRun = cur;
    } else {
      cur = 0;
    }
  }
  const fence = "`".repeat(maxRun + 1);
  const pad = code.startsWith("`") || code.endsWith("`") || (fence.length > 1 && code.startsWith(" ") && code.endsWith(" "));
  return pad ? `${fence} ${code} ${fence}` : `${fence}${code}${fence}`;
}

function richInlineNodesToMarkdown(nodes: readonly RichNodeJSON[] | undefined): string {
  if (!nodes || nodes.length === 0) return "";
  let out = "";
  const openMarks: RichMarkJSON[] = [];

  const closeTo = (keepCount: number) => {
    while (openMarks.length > keepCount) {
      const top = openMarks.pop()!;
      out += closeDelimiter(top);
    }
  };

  const applyMarks = (targetRaw: readonly RichMarkJSON[] | undefined) => {
    const target = sortMarks(targetRaw);
    let prefix = 0;
    while (prefix < openMarks.length && prefix < target.length && markKey(openMarks[prefix]) === markKey(target[prefix])) {
      prefix += 1;
    }
    closeTo(prefix);
    for (let i = prefix; i < target.length; i++) {
      const m = target[i];
      out += openDelimiter(m);
      openMarks.push(m);
    }
  };

  for (const node of nodes) {
    if (node.type === "hardBreak") {
      closeTo(0);
      out += "\n";
      continue;
    }

    if (node.type === "vvRef") {
      const attrs = (node.attrs ?? {}) as Partial<VvRefAttrs>;
      applyMarks(node.marks);
      out += formatVvRefRaw(attrs);
      continue;
    }

    if (node.type === "text") {
      const text = node.text ?? "";
      if (!text) continue;
      if (text.trim().length === 0 && openMarks.length === 0 && (node.marks?.length ?? 0) > 0) {
        out += text;
        continue;
      }
      const sorted = sortMarks(node.marks);
      if (sorted.some((m) => m.type === "code") && text.includes("`")) {
        applyMarks(sorted.filter((m) => m.type !== "code"));
        out += writeCodeSpanMarkdown(text);
        continue;
      }
      applyMarks(sorted);
      out += text;
      continue;
    }

    if (node.content && node.content.length > 0) {
      applyMarks(node.marks);
      out += richInlineNodesToMarkdown(node.content);
    }
  }

  closeTo(0);
  return out;
}

export function splitRichDocToParagraphMarkdowns(doc: RichNodeJSON | undefined): string[] {
  if (!doc) return [""];
  const blocks = doc.content ?? [];
  if (blocks.length === 0) return [""];
  return blocks.map((block) => {
    if (block.type === "hardBreak") return "";
    if (block.type === "text") return block.text ?? "";
    return richInlineNodesToMarkdown(block.content);
  });
}

export function richDocToMarkdown(doc: RichNodeJSON | undefined): string {
  return splitRichDocToParagraphMarkdowns(doc).join("\n");
}

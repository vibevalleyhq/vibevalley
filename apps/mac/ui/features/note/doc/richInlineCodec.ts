import type { RichMarkJSON, RichNodeJSON } from "nsh/base";

import { parseInlineSpans, type VvInlineMark, type VvInlineRef, type VvInlineSpan } from "../../../infra/rich";

export type VvRefKind = "note" | "issue" | "issueNumber";

export interface VvRefAttrs {
  readonly kind: VvRefKind;
  readonly id: string;
  readonly label: string;
  readonly embed?: boolean;
  readonly raw?: string;
}

// Unicode code points for ASCII + CJK boundary/inline punctuation (avoids literal CJK strings in UI source).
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

const INLINE_PUNCT_EXTRA_CODES = new Set([
  0xff0c, 0x3002, 0x3001, 0xff1b, 0xff1a, 0xff01, 0xff1f, 0xff08, 0xff09, 0x3010, 0x3011, 0x300c, 0x300d, 0x300e, 0x300f, 0x300a, 0x300b, 0x3008, 0x3009,
  0x2014, 0x2026, 0x00b7, 0x201c, 0x201d, 0x2018, 0x2019, 0xff5e, 0xffe5,
]);

const ESCAPABLE_PUNCT = new Set(["\\", "*", "_", "`", "~", "[", "]", "(", ")", "#", "!"]);

function isAsciiPunct(ch: string): boolean {
  const code = ch.charCodeAt(0);
  return (code >= 33 && code <= 47) || (code >= 58 && code <= 64) || (code >= 91 && code <= 96) || (code >= 123 && code <= 126);
}

function isInlinePunct(ch: string): boolean {
  return isAsciiPunct(ch) || INLINE_PUNCT_EXTRA_CODES.has(ch.charCodeAt(0));
}

function isWhitespaceChar(ch: string): boolean {
  return ch.trim().length === 0;
}

function isAsciiDigit(ch: string): boolean {
  const code = ch.charCodeAt(0);
  return code >= 48 && code <= 57;
}

function isAsciiIdentChar(ch: string): boolean {
  const code = ch.charCodeAt(0);
  return (code >= 48 && code <= 57) || (code >= 65 && code <= 90) || (code >= 97 && code <= 122) || code === 95;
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

type NeighborClass = "ws" | "punct" | "word";

function neighborClassOf(ch: string | undefined): NeighborClass {
  if (ch === undefined || isWhitespaceChar(ch)) return "ws";
  if (isInlinePunct(ch)) return "punct";
  return "word";
}

interface FallbackDelim {
  readonly ch: "*" | "~";
  readonly origLen: number;
  remaining: number;
  canOpen: boolean;
  canClose: boolean;
}

type FallbackNode =
  | { readonly kind: "text"; value: string }
  | { readonly kind: "code"; readonly value: string }
  | { readonly kind: "ref"; readonly target: VvInlineRef }
  | { readonly kind: "marked"; readonly mark: VvInlineMark; readonly children: FallbackNode[] }
  | { readonly kind: "delim"; readonly delim: FallbackDelim };

function countRun(str: string, start: number, ch: string): number {
  let len = 0;
  while (start + len < str.length && str[start + len] === ch) len += 1;
  return len;
}

function findClosingCodeSpan(line: string, openStart: number, tickLen: number): { readonly content: string; readonly endIdx: number } | undefined {
  const contentStart = openStart + tickLen;
  let j = contentStart;
  while (j < line.length) {
    if (line[j] === "`") {
      const run = countRun(line, j, "`");
      if (run === tickLen) {
        const raw = line.slice(contentStart, j);
        if (raw.length === 0) return undefined;
        const content = raw.length >= 2 && raw.startsWith(" ") && raw.endsWith(" ") && raw.trim().length > 0 ? raw.slice(1, -1) : raw;
        return { content, endIdx: j + tickLen };
      }
      j += run;
      continue;
    }
    j += 1;
  }
  return undefined;
}

function tryParseFallbackWikilink(
  rest: string,
  embed: boolean,
  openLen: number,
): { readonly target: VvInlineRef | undefined; readonly consumed: number } | undefined {
  const afterOpen = rest.slice(openLen);
  const closeRel = afterOpen.indexOf("]]");
  if (closeRel === -1) return undefined;
  const inner = afterOpen.slice(0, closeRel);
  if (!inner || inner.includes("[[") || inner.includes("\n")) return undefined;
  const consumed = openLen + closeRel + 2;
  const raw = rest.slice(0, consumed);
  const pipe = inner.indexOf("|");
  const targetRaw = (pipe === -1 ? inner : inner.slice(0, pipe)).trim();
  const alias = pipe === -1 ? "" : inner.slice(pipe + 1).trim();

  if (targetRaw.startsWith("note:")) {
    const id = targetRaw.slice(5).trim();
    if (id) return { target: { kind: "note", id, label: alias || id, embed, raw }, consumed };
  } else if (targetRaw.startsWith("issue:")) {
    const id = targetRaw.slice(6).trim().replace(/^#/u, "");
    if (id) return { target: { kind: "issue", id, label: alias || `#${id}`, embed, raw }, consumed };
  } else if (targetRaw.startsWith("#")) {
    const digits = targetRaw.slice(1);
    if (digits.length > 0 && [...digits].every(isAsciiDigit)) {
      return { target: { kind: "issueNumber", id: digits, label: alias || `#${digits}`, embed, raw }, consumed };
    }
  } else if (targetRaw.startsWith("channel:")) {
    const id = targetRaw.slice(8).trim();
    if (id) return { target: { kind: "channel", id, label: alias || id, embed, raw }, consumed };
  } else if (targetRaw.startsWith("project:")) {
    const id = targetRaw.slice(8).trim();
    if (id) return { target: { kind: "project", id, label: alias || id, embed, raw }, consumed };
  }
  return { target: undefined, consumed };
}

function tryParseFallbackLink(rest: string): { readonly label: string; readonly href: string; readonly consumed: number } | undefined {
  if (!rest.startsWith("[")) return undefined;
  let i = 1;
  let bracketDepth = 0;
  let closeBracket = -1;
  while (i < rest.length) {
    if (rest[i] === "\\" && i + 1 < rest.length && ESCAPABLE_PUNCT.has(rest[i + 1] ?? "")) {
      i += 2;
      continue;
    }
    if (rest[i] === "`") {
      const ticks = countRun(rest, i, "`");
      const closed = findClosingCodeSpan(rest, i, ticks);
      i = closed ? closed.endIdx : i + ticks;
      continue;
    }
    if (rest[i] === "[") {
      bracketDepth += 1;
    } else if (rest[i] === "]") {
      if (bracketDepth === 0) {
        closeBracket = i;
        break;
      }
      bracketDepth -= 1;
    }
    i += 1;
  }
  if (closeBracket <= 1 || rest[closeBracket + 1] !== "(") return undefined;
  const label = rest.slice(1, closeBracket);
  const hrefStart = closeBracket + 2;
  let j = hrefStart;
  let parenDepth = 0;
  let closeParen = -1;
  while (j < rest.length) {
    const ch = rest[j] ?? "";
    if (isWhitespaceChar(ch)) return undefined;
    if (ch === "(") {
      parenDepth += 1;
    } else if (ch === ")") {
      if (parenDepth === 0) {
        closeParen = j;
        break;
      }
      parenDepth -= 1;
    }
    j += 1;
  }
  if (closeParen <= hrefStart) return undefined;
  return { label, href: rest.slice(hrefStart, closeParen), consumed: closeParen + 1 };
}

function tryParseFallbackHashIssue(rest: string): { readonly digits: string; readonly consumed: number } | undefined {
  if (!rest.startsWith("#")) return undefined;
  let j = 1;
  while (j < rest.length && isAsciiDigit(rest[j] ?? "")) j += 1;
  if (j === 1) return undefined;
  if (j < rest.length && isAsciiIdentChar(rest[j] ?? "")) return undefined;
  return { digits: rest.slice(1, j), consumed: j };
}

function pushFallbackText(nodes: FallbackNode[], value: string): void {
  if (!value) return;
  const last = nodes.at(-1);
  if (last?.kind === "text") {
    last.value += value;
  } else {
    nodes.push({ kind: "text", value });
  }
}

function tokenizeFallbackLine(line: string, allowLinksAndRefs: boolean, isLineStart: boolean): FallbackNode[] {
  const nodes: FallbackNode[] = [];
  const delims: { readonly nodeIdx: number; readonly start: number; readonly end: number }[] = [];
  let i = 0;

  while (i < line.length) {
    const rest = line.slice(i);
    const ch = line[i] ?? "";

    if (ch === "\\" && i + 1 < line.length && ESCAPABLE_PUNCT.has(line[i + 1] ?? "")) {
      pushFallbackText(nodes, line[i + 1] ?? "");
      i += 2;
      continue;
    }

    if (ch === "`") {
      const tickLen = countRun(line, i, "`");
      const closed = findClosingCodeSpan(line, i, tickLen);
      if (closed) {
        nodes.push({ kind: "code", value: closed.content });
        i = closed.endIdx;
      } else {
        pushFallbackText(nodes, line.slice(i, i + tickLen));
        i += tickLen;
      }
      continue;
    }

    if (allowLinksAndRefs && (rest.startsWith("![[") || rest.startsWith("[["))) {
      const embed = rest.startsWith("![[");
      const openLen = embed ? 3 : 2;
      const wiki = tryParseFallbackWikilink(rest, embed, openLen);
      if (wiki) {
        if (wiki.target) nodes.push({ kind: "ref", target: wiki.target });
        else pushFallbackText(nodes, rest.slice(0, wiki.consumed));
        i += wiki.consumed;
        continue;
      }
    }

    if (allowLinksAndRefs && ch === "[" && !rest.startsWith("[[") && (i === 0 || line[i - 1] !== "[")) {
      const link = tryParseFallbackLink(rest);
      if (link) {
        nodes.push({
          kind: "marked",
          mark: { kind: "link", href: link.href },
          children: resolveFallbackDelimiters(tokenizeFallbackLine(link.label, false, false)),
        });
        i += link.consumed;
        continue;
      }
    }

    if (allowLinksAndRefs && ch === "#" && isValidHashIssueBoundary(line.slice(0, i), isLineStart)) {
      const hash = tryParseFallbackHashIssue(rest);
      if (hash) {
        nodes.push({
          kind: "ref",
          target: { kind: "issueNumber", id: hash.digits, label: `#${hash.digits}`, embed: false, raw: `#${hash.digits}` },
        });
        i += hash.consumed;
        continue;
      }
    }

    if (ch === "*") {
      const runLen = countRun(line, i, "*");
      delims.push({ nodeIdx: nodes.length, start: i, end: i + runLen });
      nodes.push({ kind: "delim", delim: { ch: "*", origLen: runLen, remaining: runLen, canOpen: false, canClose: false } });
      i += runLen;
      continue;
    }

    if (ch === "~") {
      const runLen = countRun(line, i, "~");
      if (runLen === 2) {
        delims.push({ nodeIdx: nodes.length, start: i, end: i + 2 });
        nodes.push({ kind: "delim", delim: { ch: "~", origLen: 2, remaining: 2, canOpen: false, canClose: false } });
      } else {
        pushFallbackText(nodes, line.slice(i, i + runLen));
      }
      i += runLen;
      continue;
    }

    pushFallbackText(nodes, ch);
    i += 1;
  }

  for (const d of delims) {
    const prevNode = d.nodeIdx > 0 ? nodes[d.nodeIdx - 1] : undefined;
    const nextNode: FallbackNode | undefined = nodes[d.nodeIdx + 1];
    const prevClass: NeighborClass =
      prevNode !== undefined && (prevNode.kind === "code" || prevNode.kind === "ref" || prevNode.kind === "marked")
        ? "word"
        : neighborClassOf(d.start > 0 ? line[d.start - 1] : undefined);
    const nextClass: NeighborClass =
      nextNode !== undefined && (nextNode.kind === "code" || nextNode.kind === "ref" || nextNode.kind === "marked")
        ? "word"
        : neighborClassOf(d.end < line.length ? line[d.end] : undefined);

    const leftFlanking = nextClass !== "ws" && (nextClass !== "punct" || prevClass === "ws" || prevClass === "punct");
    const rightFlanking = prevClass !== "ws" && (prevClass !== "punct" || nextClass === "ws" || nextClass === "punct");
    const node = nodes[d.nodeIdx];
    if (node?.kind === "delim") {
      node.delim.canOpen = leftFlanking;
      node.delim.canClose = rightFlanking;
    }
  }

  return nodes;
}

function materializeFallbackDelim(node: FallbackNode): FallbackNode | undefined {
  if (node.kind !== "delim") return node;
  if (node.delim.remaining <= 0) return undefined;
  return { kind: "text", value: node.delim.ch.repeat(node.delim.remaining) };
}

function resolveFallbackDelimiters(nodes: FallbackNode[]): FallbackNode[] {
  let closerIdx = 0;
  while (closerIdx < nodes.length) {
    const closerNode = nodes[closerIdx];
    if (closerNode?.kind !== "delim" || !closerNode.delim.canClose || closerNode.delim.remaining <= 0) {
      closerIdx += 1;
      continue;
    }
    const closer = closerNode.delim;
    let openerIdx = -1;
    for (let k = closerIdx - 1; k >= 0; k--) {
      const candidate = nodes[k];
      if (candidate?.kind !== "delim") continue;
      const opener = candidate.delim;
      if (opener.ch !== closer.ch || !opener.canOpen || opener.remaining <= 0) continue;
      if (
        closer.ch === "*" &&
        (opener.canClose || closer.canOpen) &&
        (opener.origLen + closer.origLen) % 3 === 0 &&
        (opener.origLen % 3 !== 0 || closer.origLen % 3 !== 0)
      ) {
        continue;
      }
      if (closer.ch === "~" && (opener.remaining < 2 || closer.remaining < 2)) continue;
      openerIdx = k;
      break;
    }
    if (openerIdx === -1) {
      closerIdx += 1;
      continue;
    }
    const openerNode = nodes[openerIdx];
    if (openerNode?.kind !== "delim") {
      closerIdx += 1;
      continue;
    }
    const opener = openerNode.delim;
    const useCount = closer.ch === "~" ? 2 : opener.remaining >= 2 && closer.remaining >= 2 ? 2 : 1;
    const mark: VvInlineMark = closer.ch === "~" ? { kind: "strike" } : useCount === 2 ? { kind: "bold" } : { kind: "italic" };
    opener.remaining -= useCount;
    closer.remaining -= useCount;

    const drained = nodes.splice(openerIdx + 1, closerIdx - openerIdx - 1);
    const inner: FallbackNode[] = [];
    for (const item of drained) {
      const m = materializeFallbackDelim(item);
      if (m) inner.push(m);
    }
    const wrapped: FallbackNode = { kind: "marked", mark, children: inner };
    nodes.splice(openerIdx + 1, 0, wrapped);
    const newCloserIdx = openerIdx + 2;

    if (closer.remaining === 0) {
      nodes.splice(newCloserIdx, 1);
    }
    if (opener.remaining === 0) {
      nodes.splice(openerIdx, 1);
      closerIdx = newCloserIdx - 1;
    } else {
      closerIdx = newCloserIdx;
    }
  }
  const out: FallbackNode[] = [];
  for (const node of nodes) {
    const m = materializeFallbackDelim(node);
    if (m) out.push(m);
  }
  return out;
}

function canonicalVvMarks(marks: readonly VvInlineMark[]): VvInlineMark[] {
  if (marks.length === 0) return [];
  const seen = new Set<string>();
  const unique: VvInlineMark[] = [];
  for (const m of marks) {
    const key = m.kind === "link" ? `link:${m.href ?? ""}` : m.kind;
    if (seen.has(key)) continue;
    seen.add(key);
    unique.push(m);
  }
  unique.sort((a, b) => {
    const oa = markOrderOf(a.kind);
    const ob = markOrderOf(b.kind);
    if (oa !== ob) return oa - ob;
    return (a.href ?? "").localeCompare(b.href ?? "");
  });
  return unique;
}

function vvMarksEqual(a: readonly VvInlineMark[], b: readonly VvInlineMark[]): boolean {
  if (a.length !== b.length) return false;
  for (let i = 0; i < a.length; i++) {
    if (a[i]?.kind !== b[i]?.kind || (a[i]?.href ?? null) !== (b[i]?.href ?? null)) return false;
  }
  return true;
}

function pushVvTextSpan(out: VvInlineSpan[], text: string, marks: VvInlineMark[]): void {
  if (!text) return;
  const prev = out.at(-1);
  if (prev?.kind === "text" && typeof prev.text === "string" && vvMarksEqual(prev.marks, marks)) {
    prev.text = `${prev.text}${text}`;
    return;
  }
  out.push({ kind: "text", text, marks });
}

function flattenFallbackNodes(nodes: readonly FallbackNode[], active: VvInlineMark[], out: VvInlineSpan[]): void {
  for (const node of nodes) {
    if (node.kind === "text") {
      pushVvTextSpan(out, node.value, canonicalVvMarks(active));
    } else if (node.kind === "code") {
      pushVvTextSpan(out, node.value, canonicalVvMarks([...active, { kind: "code" }]));
    } else if (node.kind === "ref") {
      out.push({ kind: "ref", target: node.target, marks: canonicalVvMarks(active) });
    } else if (node.kind === "marked") {
      active.push(node.mark);
      flattenFallbackNodes(node.children, active, out);
      active.pop();
    }
  }
}

function parseFallbackInlineSpans(text: string): VvInlineSpan[] {
  if (!text) return [];
  const normalized = text.includes("\r") ? text.replace(/\r\n?/gu, "\n") : text;
  const lines = normalized.split("\n");
  const out: VvInlineSpan[] = [];
  for (let i = 0; i < lines.length; i++) {
    if (i > 0) out.push({ kind: "hardBreak", marks: [] });
    const line = lines[i] ?? "";
    if (line.length > 0) {
      const resolved = resolveFallbackDelimiters(tokenizeFallbackLine(line, true, true));
      flattenFallbackNodes(resolved, [], out);
    }
  }
  return out;
}

/**
 * Parses inline Markdown into structured `VvInlineSpan`s using the native Rust `VvCore.parseInlineSpans`
 * parser whenever `"vibevalley/rich"` is loaded, falling back to an identical CommonMark-style stack in
 * headless `nsh test` runs.
 */
export function parseDocInlineSpans(text: string): readonly VvInlineSpan[] {
  if (!text) return [];
  return parseInlineSpans(text) ?? parseFallbackInlineSpans(text);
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

export function inlineSpansToRichNodes(spans: readonly VvInlineSpan[]): RichNodeJSON[] {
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

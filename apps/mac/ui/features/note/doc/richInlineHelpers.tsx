import { untracked, View, type JSX, type ViewRef } from "nsh";
import { type RichEditorSelection, type RichNodeJSON, type RichSelectionJSON } from "nsh/base";

import type { DocBlock } from "@vibevalley/protocol";

import { createContext } from "../../../infra/solid";
import { useVdpNode } from "../../../infra/vdpProbe";
import type { BlockEditorCaretRect, RegisterCaretResolver } from "./blockEditorShared";
import { richDocToMarkdown, type VvRefAttrs } from "./richInlineCodec";

export function FormatBarBox(props: { readonly testId?: string | undefined; readonly column?: boolean | undefined; readonly children: JSX.Element }) {
  let barRef: ViewRef | undefined;
  const tid = untracked(() => props.testId);
  if (tid !== undefined) {
    useVdpNode({
      testId: tid,
      role: "toolbar",
      getRef: () => barRef,
    });
  }
  return (
    <View
      ref={(el) => {
        barRef = el;
      }}
      testID={props.testId}
      class={`rounded-md border border-line bg-elevated shadow-float ${props.column === true ? "w-44 gap-px p-1" : "flex-row items-center gap-0.5 px-1 py-0.5"}`}
    >
      {props.children}
    </View>
  );
}

export interface RichInlineBlockBridge {
  readonly getGapFromPrevBlockBottom?: (() => number) | undefined;
  readonly onPasteMarkdownBlocks?: ((blockId: string, blocks: readonly DocBlock[], beforeText: string, afterText: string) => void) | undefined;
  readonly onRegisterCaretResolver?: RegisterCaretResolver | undefined;
  /** A collaborator's caret is in the block: its read-only fields keep an unseen editor, which is what places that caret. */
  readonly hasRemoteCaret?: (() => boolean) | undefined;
  readonly onExtendSelection?: ((blockId: string, dir: "prev" | "next") => void) | undefined;
  readonly onUndoFallback?: (() => boolean) | undefined;
  readonly onRedoFallback?: (() => boolean) | undefined;
  /** Tab nests the block under the sibling above it, Shift-Tab moves it out one level; a field's own `onTab` wins. */
  readonly onIndent?: ((blockId: string, outdent: boolean) => void) | undefined;
  /** A field's menu (slash, link) opened or closed: the doc keeps collaborators' name labels off it while open. */
  readonly onPopupOpen?: ((blockId: string, open: boolean) => void) | undefined;
}

export const RichInlineBlockBridgeContext = createContext<RichInlineBlockBridge | undefined>(undefined);

export interface RichInlineCaretContext {
  readonly plainBeforeCaret: string;
  readonly pmFrom: number;
  readonly pmTo: number;
  readonly pmPositions: readonly number[];
  readonly selectionEmpty: boolean;
  readonly onFirstLine: boolean;
  readonly onLastLine: boolean;
  readonly atStart: boolean;
  readonly atEnd: boolean;
}

export interface RichInlineFieldRef {
  focus: (caret?: "start" | "end" | number) => void;
  blur: () => void;
  applyMark: (mark: "bold" | "italic" | "code" | "strike") => void;
  insertText: (text: string) => void;
  insertVvRef: (attrs: VvRefAttrs, trailingSpace?: boolean) => void;
  replaceRangeWithVvRef: (pmFrom: number, pmTo: number, attrs: VvRefAttrs, trailingSpace?: boolean) => void;
  deleteRangeAndSync: (pmFrom: number, pmTo: number) => string;
}

export function paragraphEndPos(doc: RichNodeJSON | undefined): number {
  const first = doc?.content?.[0];
  if (!first || !first.content) return 1;
  let size = 0;
  for (const child of first.content) {
    if (child.type === "text") {
      size += (child.text ?? "").length;
    } else {
      size += 1;
    }
  }
  return 1 + size;
}

export function resolveCaretPmPos(doc: RichNodeJSON | undefined, target: "start" | "end" | number | undefined): number {
  if (target === "start") return 1;
  const end = paragraphEndPos(doc);
  if (target === "end" || target === undefined) return end;
  const first = doc?.content?.[0];
  if (!first || !first.content) return 1;
  let offset = Math.max(0, target);
  let pmCursor = 1;
  for (const child of first.content) {
    const len = child.type === "text" ? (child.text ?? "").length : 1;
    if (offset <= len) return pmCursor + offset;
    offset -= len;
    pmCursor += len;
  }
  return end;
}

export function normalizeSelection(sel: RichEditorSelection | RichSelectionJSON | undefined): RichEditorSelection {
  if (!sel) return { kind: "text", anchor: 1, head: 1, from: 1, to: 1, empty: true };
  if ("from" in sel && typeof sel.from === "number" && typeof sel.to === "number") {
    const kind: RichEditorSelection["kind"] = sel.kind === "node" || sel.kind === "all" ? sel.kind : "text";
    return {
      kind,
      anchor: typeof sel.anchor === "number" ? sel.anchor : sel.from,
      head: typeof sel.head === "number" ? sel.head : sel.to,
      from: sel.from,
      to: sel.to,
      empty: typeof sel.empty === "boolean" ? sel.empty : sel.from === sel.to,
    };
  }
  const anchor = typeof sel.anchor === "number" ? sel.anchor : 1;
  const head = typeof sel.head === "number" ? sel.head : anchor;
  const from = Math.min(anchor, head);
  const to = Math.max(anchor, head);
  const kind: RichEditorSelection["kind"] = "type" in sel && (sel.type === "node" || sel.type === "all") ? sel.type : "text";
  return {
    kind,
    anchor,
    head,
    from,
    to,
    empty: from === to,
  };
}

export function buildCaretContext(doc: RichNodeJSON | undefined, rawSel: RichEditorSelection | RichSelectionJSON): RichInlineCaretContext {
  const sel = normalizeSelection(rawSel);
  const first = doc?.content?.[0];
  const children = first?.content ?? [];
  const endPos = paragraphEndPos(doc);
  let pmCursor = 1;
  let plainBeforeCaret = "";
  const pmPositions: number[] = [];
  let hasBreakAfterCaret = false;

  for (const child of children) {
    if (child.type === "text") {
      const txt = child.text ?? "";
      for (let i = 0; i < txt.length; i++) {
        const pos = pmCursor + i;
        if (pos < sel.to) {
          plainBeforeCaret += txt[i];
          pmPositions.push(pos);
        }
      }
      pmCursor += txt.length;
    } else if (child.type === "hardBreak") {
      if (pmCursor < sel.to) {
        plainBeforeCaret += "\n";
        pmPositions.push(pmCursor);
      } else {
        hasBreakAfterCaret = true;
      }
      pmCursor += 1;
    } else {
      if (pmCursor < sel.to) {
        plainBeforeCaret += "\uFFFC";
        pmPositions.push(pmCursor);
      }
      pmCursor += 1;
    }
  }

  return {
    plainBeforeCaret,
    pmFrom: sel.from,
    pmTo: sel.to,
    pmPositions,
    selectionEmpty: sel.empty,
    onFirstLine: !plainBeforeCaret.includes("\n"),
    onLastLine: !hasBreakAfterCaret,
    atStart: sel.empty && sel.from <= 1,
    atEnd: sel.empty && sel.to >= endPos,
  };
}

export function normalizeCaretRect(raw: unknown): BlockEditorCaretRect | undefined {
  if (typeof raw !== "object" || raw === null) return undefined;
  const r = raw as { x?: unknown; y?: unknown; width?: unknown; height?: unknown };
  if (typeof r.x !== "number" || typeof r.y !== "number") return undefined;
  return {
    x: r.x,
    y: r.y,
    width: typeof r.width === "number" ? r.width : 2,
    height: typeof r.height === "number" ? r.height : 20,
  };
}

export function sliceParagraphMarkdown(doc: RichNodeJSON | undefined, pmFrom: number, pmTo: number): { readonly before: string; readonly after: string } {
  const first = doc?.content?.[0];
  if (!first?.content) return { before: "", after: "" };
  const beforeNodes: RichNodeJSON[] = [];
  const afterNodes: RichNodeJSON[] = [];
  let cursor = 1;
  for (const child of first.content) {
    if (child.type === "text") {
      const txt = child.text ?? "";
      const start = cursor;
      const end = cursor + txt.length;
      if (start < pmFrom) {
        const takeEnd = Math.min(txt.length, pmFrom - start);
        if (takeEnd > 0) beforeNodes.push({ ...child, text: txt.slice(0, takeEnd) });
      }
      if (end > pmTo) {
        const takeStart = Math.max(0, pmTo - start);
        if (takeStart < txt.length) afterNodes.push({ ...child, text: txt.slice(takeStart) });
      }
      cursor = end;
    } else {
      if (cursor < pmFrom) beforeNodes.push(child);
      else if (cursor >= pmTo) afterNodes.push(child);
      cursor += 1;
    }
  }
  const before = richDocToMarkdown({ type: "doc", content: [{ type: "paragraph", content: beforeNodes }] });
  const after = richDocToMarkdown({ type: "doc", content: [{ type: "paragraph", content: afterNodes }] });
  return { before, after };
}

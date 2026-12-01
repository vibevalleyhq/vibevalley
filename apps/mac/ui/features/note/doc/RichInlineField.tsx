import { computed, cleanup, effect, keymap, signal, Text, untracked, View, type JSX, type ViewRef } from "nsh";
import {
  Bold,
  Code,
  createRichEditor,
  defineExtension,
  Document,
  HardBreak,
  History,
  Italic,
  Paragraph,
  RichEditor,
  RichEditorPlugin,
  richExtension,
  RichLink,
  Strike,
  deleteRange,
  insertContentAt,
  insertText,
  markdown,
  setTextSelection,
  toggleMark,
  typographyRules,
  type RichEditorSelection,
  type RichNodeJSON,
  type RichSelectionJSON,
} from "nsh/base";

import { t } from "@vibevalley/i18n";
import type { DocBlock, Issue, IssueId, Note, NoteId } from "@vibevalley/protocol";

import { hasOpenModal } from "../../../design/Dialog";
import { Icon } from "../../../design/Icon";
import { Bubble } from "../../../design/Tip";
import { useTimeout } from "../../../infra/base/timer";
import { createContext, useContext } from "../../../infra/solid";
import { useVdpNode } from "../../../infra/vdpProbe";
import type { BlockEditorCaretRect, BlockEditorTelemetryPatch, FocusRequest, RegisterCaretResolver } from "./blockEditorShared";
import {
  computeFormatBarPlacement,
  FORMAT_BAR_TURN_INTO_OPTIONS,
  isTurnIntoActive,
  parseMarkdownToBlocks,
  shouldAutoSplitPasteMarkdown,
  slashCommandLabel,
  turnBlockInto,
} from "./docOps";
import { createEditorCallbackRelease } from "./editorCallbacks";
import { createVvRefNode, labelVvRefs, markdownToRichDoc, richDocToMarkdown, splitRichDocToParagraphMarkdowns, type VvRefAttrs } from "./richInlineCodec";
import {
  openVvRef,
  RICH_INLINE_CONTENT_CLASS,
  RICH_INLINE_MARK_CLASSES,
  RICH_INLINE_REF_CLASS,
  RICH_INLINE_TEXT_CLASS,
  RichInlineRead,
  vvRefDisplay,
} from "./RichInlineRead";

function FormatBarBox(props: { readonly testId?: string | undefined; readonly column?: boolean | undefined; readonly children: JSX.Element }) {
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

function paragraphEndPos(doc: RichNodeJSON | undefined): number {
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

function resolveCaretPmPos(doc: RichNodeJSON | undefined, target: "start" | "end" | number | undefined): number {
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

function normalizeSelection(sel: RichEditorSelection | RichSelectionJSON | undefined): RichEditorSelection {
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

function buildCaretContext(doc: RichNodeJSON | undefined, rawSel: RichEditorSelection | RichSelectionJSON): RichInlineCaretContext {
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

function normalizeCaretRect(raw: unknown): BlockEditorCaretRect | undefined {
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

function sliceParagraphMarkdown(doc: RichNodeJSON | undefined, pmFrom: number, pmTo: number): { readonly before: string; readonly after: string } {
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

export interface RichInlineFieldProps {
  readonly testID: string;
  readonly blockId?: string | undefined;
  readonly accessibilityLabel?: string | undefined;
  readonly value: string;
  readonly placeholder?: string | undefined;
  readonly editable?: boolean | undefined;
  readonly notes?: readonly Note[] | undefined;
  readonly issues?: readonly Issue[] | undefined;
  readonly focused?: boolean | undefined;
  readonly autoFocus?: boolean | undefined;
  readonly focusRequest?: FocusRequest | undefined;
  readonly popupOpen?: boolean | undefined;
  readonly showBubbleMenu?: boolean | undefined;
  /** The block the format bar's "turn into" converts; without it the bar has marks only. */
  readonly turnIntoBlock?: DocBlock | undefined;
  readonly onTurnInto?: ((next: DocBlock) => void) | undefined;
  readonly gapFromPrevBlockBottom?: number | undefined;
  readonly enterBehavior?: "split" | "submit" | undefined;
  readonly lineHeightPx?: number | undefined;
  readonly class?: string | undefined;
  readonly contentClass?: string | undefined;
  readonly textClass?: string | undefined;
  readonly ref?: ((api: RichInlineFieldRef) => void) | undefined;
  readonly onUpdate: (nextMarkdown: string, ctx: RichInlineCaretContext) => void;
  readonly onSplit?: ((beforeMarkdown: string, afterMarkdown: string) => void) | undefined;
  readonly onEnter?: ((currentMarkdown: string) => void) | undefined;
  readonly onSubmit?: (() => void) | undefined;
  readonly onTab?: ((shiftKey: boolean) => boolean) | undefined;
  readonly onMergeBackward?: (() => void) | undefined;
  readonly onFocusAdjacent?: ((dir: "prev" | "next") => void) | undefined;
  readonly onExtendSelection?: ((dir: "prev" | "next") => void) | undefined;
  readonly onPasteMarkdownBlocks?: ((blocks: readonly DocBlock[], beforeText: string, afterText: string) => void) | undefined;
  readonly onUndoFallback?: (() => boolean) | undefined;
  readonly onRedoFallback?: (() => boolean) | undefined;
  readonly onRegisterCaretResolver?: RegisterCaretResolver | undefined;
  readonly onCapturedPopupKey?: ((key: string) => void) | undefined;
  readonly onSelectionChange?: ((ctx: RichInlineCaretContext) => void) | undefined;
  readonly onFocus?: (() => void) | undefined;
  readonly onBlur?: (() => void) | undefined;
  readonly onOpenNote?: ((id: NoteId) => void) | undefined;
  readonly onOpenIssue?: ((id: IssueId) => void) | undefined;
  readonly onEditorTelemetry?: ((patch: BlockEditorTelemetryPatch) => void) | undefined;
}

/** How long a field keeps its editor after losing the focus: a press that moves the focus back within it (a menu, the format bar) finds the editor still there. */
const EDITOR_RELEASE_MS = 120;
/** How long a new editor may wait for the focus it was mounted for (a busy main thread delivers it late) before it is given up. */
const EDITOR_FOCUS_WAIT_MS = 1000;

/** On every mounted editor, so a test can count the editors alive. */
const RICH_INLINE_EDITOR_TEST_ID = "doc-rich-editor";

type CaretTarget = "start" | "end" | number;

interface RichInlineEditorProps extends Omit<RichInlineFieldProps, "focused" | "autoFocus" | "focusRequest" | "ref"> {
  readonly takeFocus: boolean;
  readonly initialCaret?: CaretTarget | undefined;
  readonly hostRef: (el: ViewRef) => void;
  readonly ref: (api: RichInlineFieldRef) => void;
}

function RichInlineEditor(props: RichInlineEditorProps) {
  const bridge = useContext(RichInlineBlockBridgeContext);
  const initialMarkdown = untracked(() => props.value);
  let lastKnownMarkdown = initialMarkdown;
  const takeFocusOnMount = untracked(() => props.takeFocus);
  let pendingCaretTarget: CaretTarget | undefined = untracked(() => (props.takeFocus ? props.initialCaret : undefined));
  const focusRetryTimer = useTimeout();

  const focused = signal(false);
  const selState = signal<RichEditorSelection>({
    kind: "text",
    anchor: 1,
    head: 1,
    from: 1,
    to: 1,
    empty: true,
  });
  const docRevision = signal(0);
  const laidOut = signal(0);

  const callbacks = createEditorCallbackRelease();
  const pluginPrefix = untracked(() => props.testID);
  const popupPlugin = new RichEditorPlugin(`vv-popup-${pluginPrefix}`);
  popupPlugin.captureKeys(
    ["ArrowUp", "ArrowDown", "Enter", "Tab", "Escape"],
    callbacks.wrap((key) => {
      props.onCapturedPopupKey?.(key);
    }, undefined),
  );

  const backspacePlugin = new RichEditorPlugin(`vv-bs-${pluginPrefix}`);
  backspacePlugin.captureKeys(
    ["Backspace"],
    callbacks.wrap(() => {
      props.onMergeBackward?.();
    }, undefined),
  );

  const upPlugin = new RichEditorPlugin(`vv-up-${pluginPrefix}`);
  upPlugin.captureKeys(
    ["ArrowUp"],
    callbacks.wrap(() => {
      props.onFocusAdjacent?.("prev");
    }, undefined),
  );

  const downPlugin = new RichEditorPlugin(`vv-down-${pluginPrefix}`);
  downPlugin.captureKeys(
    ["ArrowDown"],
    callbacks.wrap(() => {
      props.onFocusAdjacent?.("next");
    }, undefined),
  );

  const submitPlugin = new RichEditorPlugin(`vv-submit-${pluginPrefix}`);
  submitPlugin.captureKeys(
    ["Enter"],
    callbacks.wrap(() => {
      props.onSubmit?.();
    }, undefined),
  );

  const tabPlugin = new RichEditorPlugin(`vv-tab-${pluginPrefix}`);
  tabPlugin.captureKeys(
    ["Tab", "Shift-Tab"],
    callbacks.wrap((key) => {
      const outdent = key === "Shift-Tab";
      if (props.onTab) props.onTab(outdent);
      else if (props.blockId) bridge?.onIndent?.(props.blockId, outdent);
    }, undefined),
  );

  const shiftUpPlugin = new RichEditorPlugin(`vv-sup-${pluginPrefix}`);
  shiftUpPlugin.captureKeys(
    ["Shift-ArrowUp"],
    callbacks.wrap(() => {
      if (props.onExtendSelection) props.onExtendSelection("prev");
      else if (props.blockId) bridge?.onExtendSelection?.(props.blockId, "prev");
    }, undefined),
  );

  const shiftDownPlugin = new RichEditorPlugin(`vv-sdown-${pluginPrefix}`);
  shiftDownPlugin.captureKeys(
    ["Shift-ArrowDown"],
    callbacks.wrap(() => {
      if (props.onExtendSelection) props.onExtendSelection("next");
      else if (props.blockId) bridge?.onExtendSelection?.(props.blockId, "next");
    }, undefined),
  );

  // With a doc-level history, Mod-z always goes there: the editor's own History would undo
  // first, and its undo would reach the doc as a fresh edit that the next Mod-z re-applies.
  const undoFallbackPlugin = new RichEditorPlugin(`vv-undo-${pluginPrefix}`);
  undoFallbackPlugin.captureKeys(
    ["Mod-z"],
    callbacks.wrap(() => {
      if (props.onUndoFallback) props.onUndoFallback();
      else bridge?.onUndoFallback?.();
    }, undefined),
  );

  const redoFallbackPlugin = new RichEditorPlugin(`vv-redo-${pluginPrefix}`);
  redoFallbackPlugin.captureKeys(
    ["Mod-Shift-z"],
    callbacks.wrap(() => {
      if (props.onRedoFallback) props.onRedoFallback();
      else bridge?.onRedoFallback?.();
    }, undefined),
  );

  const pastePlugin = new RichEditorPlugin(`vv-paste-${pluginPrefix}`);
  pastePlugin.handlePaste(
    callbacks.wrap((_slice, clipboard) => {
      const pasteHandler =
        props.onPasteMarkdownBlocks ??
        (props.blockId && bridge?.onPasteMarkdownBlocks
          ? (blocks: readonly DocBlock[], beforeText: string, afterText: string) =>
              bridge.onPasteMarkdownBlocks?.(props.blockId!, blocks, beforeText, afterText)
          : undefined);
      if (!pasteHandler) return false;
      const text = clipboard.text ?? "";
      if (!shouldAutoSplitPasteMarkdown(text)) return false;
      const parsed = parseMarkdownToBlocks(text);
      if (parsed.length === 0) return false;
      if (parsed.length === 1 && parsed[0].type === "prose") return false;
      const sel = normalizeSelection(editor.selection);
      const { before, after } = sliceParagraphMarkdown(editor.doc, sel.from, sel.to);
      pasteHandler(parsed, before, after);
      return true;
    }, false),
  );

  // Native styled text, not a JS node view: a JS node view keeps its whole editor alive after unmount, leaking every visited doc.
  const refDisplay = (attrs: Partial<VvRefAttrs>): string => vvRefDisplay(attrs, props.notes ?? [], props.issues ?? []);
  const openRef = (attrs: Partial<VvRefAttrs>) => openVvRef(attrs, props.issues ?? [], props.onOpenNote, props.onOpenIssue);

  const vvRefExtension = defineExtension({
    name: "vvRef",
    node: {
      group: "inline",
      inline: true,
      atom: true,
      selectable: true,
      attrs: {
        kind: { default: "note" },
        id: { default: "" },
        label: { default: "" },
        embed: { default: false },
        raw: { default: "" },
        display: { default: "" },
      },
      renderText: "{display}",
    },
  });

  const vvKeyPluginsExtension = defineExtension({
    name: "vvKeyPlugins",
    priority: 1000,
    addInputRules: () => typographyRules(),
    addProseMirrorPlugins: () => [
      popupPlugin,
      submitPlugin,
      tabPlugin,
      backspacePlugin,
      upPlugin,
      downPlugin,
      shiftUpPlugin,
      shiftDownPlugin,
      undoFallbackPlugin,
      redoFallbackPlugin,
      pastePlugin,
      markdown({ blockRules: false, inlineRules: true, paste: true, copyAsMarkdown: true }),
    ],
  });

  const inlineCodeExtension = Code.extend({ mark: { excludes: "" } });

  const createSafeDoc = (rawMarkdown: string): RichNodeJSON => {
    try {
      return labelVvRefs(
        markdownToRichDoc(rawMarkdown),
        untracked(() => refDisplay),
      );
    } catch {
      return {
        type: "doc",
        content: [rawMarkdown ? { type: "paragraph", content: [{ type: "text", text: rawMarkdown }] } : { type: "paragraph" }],
      };
    }
  };

  const editor = createRichEditor({
    extensions: [
      vvKeyPluginsExtension,
      Document,
      Paragraph,
      richExtension("text"),
      HardBreak,
      Bold,
      Italic,
      inlineCodeExtension,
      Strike,
      RichLink,
      History,
      vvRefExtension,
    ],
    doc: createSafeDoc(initialMarkdown),
    editable: untracked(() => props.editable !== false),
  });

  const readCaretRects = (pmPos: number): { readonly local?: BlockEditorCaretRect | undefined; readonly page?: BlockEditorCaretRect | undefined } => {
    try {
      const local = normalizeCaretRect(editor.coordsAtPos(pmPos));
      const page = normalizeCaretRect(editor.pageCoordsAtPos(pmPos));
      return { local, page };
    } catch {
      return {};
    }
  };

  const emitTelemetry = (ctx: RichInlineCaretContext, valueOverride?: string) => {
    if (!props.onEditorTelemetry || !props.blockId) return;
    const { local, page } = readCaretRects(ctx.pmTo);
    props.onEditorTelemetry({
      focusedBlockId: props.blockId,
      activeTestId: props.testID,
      value: valueOverride ?? lastKnownMarkdown,
      selection: { start: Math.max(0, ctx.pmFrom - 1), end: Math.max(0, ctx.pmTo - 1) },
      ...(local !== undefined ? { caretBounds: local } : {}),
      ...(page !== undefined ? { caretPageBounds: page } : {}),
    });
  };

  const syncCaptureFlags = (ctx: RichInlineCaretContext) => {
    const isOpen = props.popupOpen === true;
    const isFocused = untracked(focused);
    const hasExtend = props.onExtendSelection !== undefined || (props.blockId !== undefined && bridge?.onExtendSelection !== undefined);
    const hasUndo = props.onUndoFallback !== undefined || bridge?.onUndoFallback !== undefined;
    const hasRedo = props.onRedoFallback !== undefined || bridge?.onRedoFallback !== undefined;
    popupPlugin.capturing = isFocused && isOpen;
    submitPlugin.capturing = isFocused && !isOpen && props.enterBehavior === "submit";
    tabPlugin.capturing = isFocused && !isOpen && (props.onTab !== undefined || (props.blockId !== undefined && bridge?.onIndent !== undefined));
    backspacePlugin.capturing = isFocused && !isOpen && ctx.atStart && props.onMergeBackward !== undefined;
    upPlugin.capturing = isFocused && !isOpen && ctx.selectionEmpty && ctx.onFirstLine && props.onFocusAdjacent !== undefined;
    downPlugin.capturing = isFocused && !isOpen && ctx.selectionEmpty && ctx.onLastLine && props.onFocusAdjacent !== undefined;
    shiftUpPlugin.capturing = isFocused && !isOpen && ctx.onFirstLine && hasExtend;
    shiftDownPlugin.capturing = isFocused && !isOpen && ctx.onLastLine && hasExtend;
    undoFallbackPlugin.capturing = isFocused && hasUndo;
    redoFallbackPlugin.capturing = isFocused && hasRedo;
  };

  effect(() => {
    const isOpen = props.popupOpen === true;
    const isFocused = focused();
    const sel = selState();
    docRevision();
    const ctx = buildCaretContext(editor.doc, sel);
    const hasExtend = props.onExtendSelection !== undefined || (props.blockId !== undefined && bridge?.onExtendSelection !== undefined);
    const hasUndo = props.onUndoFallback !== undefined || bridge?.onUndoFallback !== undefined;
    const hasRedo = props.onRedoFallback !== undefined || bridge?.onRedoFallback !== undefined;
    popupPlugin.capturing = isFocused && isOpen;
    submitPlugin.capturing = isFocused && !isOpen && props.enterBehavior === "submit";
    tabPlugin.capturing = isFocused && !isOpen && (props.onTab !== undefined || (props.blockId !== undefined && bridge?.onIndent !== undefined));
    backspacePlugin.capturing = isFocused && !isOpen && ctx.atStart && props.onMergeBackward !== undefined;
    upPlugin.capturing = isFocused && !isOpen && ctx.selectionEmpty && ctx.onFirstLine && props.onFocusAdjacent !== undefined;
    downPlugin.capturing = isFocused && !isOpen && ctx.selectionEmpty && ctx.onLastLine && props.onFocusAdjacent !== undefined;
    shiftUpPlugin.capturing = isFocused && !isOpen && ctx.onFirstLine && hasExtend;
    shiftDownPlugin.capturing = isFocused && !isOpen && ctx.onLastLine && hasExtend;
    undoFallbackPlugin.capturing = isFocused && hasUndo;
    redoFallbackPlugin.capturing = isFocused && hasRedo;
  });

  effect(() => {
    const isEditable = props.editable !== false;
    if (editor.isEditable !== isEditable) {
      editor.setEditable(isEditable);
    }
  });

  effect(() => {
    const external = props.value;
    if (external === lastKnownMarkdown) return;
    lastKnownMarkdown = external;
    const wasFocused = editor.isFocused;
    editor.setContent(createSafeDoc(external), "json");
    docRevision.set(untracked(docRevision) + 1);
    if (wasFocused || pendingCaretTarget !== undefined) {
      const targetPos = pendingCaretTarget !== undefined ? resolveCaretPmPos(editor.doc, pendingCaretTarget) : paragraphEndPos(editor.doc);
      editor.run(setTextSelection(targetPos));
    }
  });

  // Moving a block (Tab, Shift-Tab) unmounts its editor while a focus queued here is still pending.
  let disposed = false;
  const focusWithCaret = (caret?: CaretTarget) => {
    pendingCaretTarget = caret;
    queueMicrotask(() => {
      if (disposed || hasOpenModal()) return;
      focused.set(true);
      editor.focus();
      const targetPos = resolveCaretPmPos(editor.doc, caret);
      editor.run(setTextSelection(targetPos));
      const ctx = buildCaretContext(editor.doc, editor.selection);
      syncCaptureFlags(ctx);
      emitTelemetry(ctx);
    });
    focusRetryTimer(() => {
      if (disposed || hasOpenModal() || editor.isFocused) return;
      pendingCaretTarget = caret;
      focused.set(true);
      editor.focus();
      const targetPos = resolveCaretPmPos(editor.doc, caret);
      editor.run(setTextSelection(targetPos));
      const ctx = buildCaretContext(editor.doc, editor.selection);
      syncCaptureFlags(ctx);
      emitTelemetry(ctx);
    }, 16);
  };

  if (takeFocusOnMount) focusWithCaret(pendingCaretTarget);

  const handleDocChange = () => {
    const doc = editor.doc;
    const sel = normalizeSelection(editor.selection);
    selState.set(sel);
    docRevision.set(untracked(docRevision) + 1);

    const blocks = doc.content ?? [];
    if (blocks.length > 1) {
      const parts = splitRichDocToParagraphMarkdowns(doc);
      const beforeMd = parts[0] ?? "";
      const afterMd = parts.slice(1).join("\n");
      lastKnownMarkdown = beforeMd;
      if (props.enterBehavior === "submit") {
        editor.setContent(createSafeDoc(beforeMd), "json");
        props.onUpdate(beforeMd, buildCaretContext(editor.doc, editor.selection));
        props.onSubmit?.();
        return;
      }
      if (props.onSplit) {
        focused.set(false);
        editor.blur();
      }
      editor.setContent(createSafeDoc(beforeMd), "json");
      if (props.onSplit) {
        props.onSplit(beforeMd, afterMd);
      } else if (props.onEnter) {
        props.onEnter(beforeMd);
      } else {
        props.onUpdate(beforeMd, buildCaretContext(editor.doc, editor.selection));
      }
      return;
    }

    const nextMd = richDocToMarkdown(doc);
    const ctx = buildCaretContext(doc, sel);
    syncCaptureFlags(ctx);
    if (nextMd !== lastKnownMarkdown) {
      lastKnownMarkdown = nextMd;
      props.onUpdate(nextMd, ctx);
    }
    if (untracked(focused)) {
      emitTelemetry(ctx, nextMd);
    }
  };

  const api: RichInlineFieldRef = {
    focus: focusWithCaret,
    blur: () => editor.blur(),
    applyMark: (mark) => {
      editor.focus();
      editor.run(toggleMark(mark));
      handleDocChange();
    },
    insertText: (text) => {
      editor.focus();
      editor.run(insertText(text));
      handleDocChange();
    },
    insertVvRef: (attrs, trailingSpace = true) => {
      const content: RichNodeJSON[] = [labelVvRefs(createVvRefNode(attrs), refDisplay)];
      if (trailingSpace) content.push({ type: "text", text: " " });
      editor.focus();
      editor.run(insertContentAt(normalizeSelection(editor.selection).to, content, { updateSelection: true }));
      handleDocChange();
    },
    replaceRangeWithVvRef: (pmFrom, pmTo, attrs, trailingSpace = true) => {
      const content: RichNodeJSON[] = [labelVvRefs(createVvRefNode(attrs), refDisplay)];
      if (trailingSpace) content.push({ type: "text", text: " " });
      editor.focus();
      editor.run(insertContentAt({ from: pmFrom, to: pmTo }, content, { updateSelection: true }));
      handleDocChange();
    },
    deleteRangeAndSync: (pmFrom, pmTo) => {
      editor.run(deleteRange({ from: pmFrom, to: pmTo }));
      const nextMd = richDocToMarkdown(editor.doc);
      lastKnownMarkdown = nextMd;
      docRevision.set(untracked(docRevision) + 1);
      return nextMd;
    },
  };

  props.ref(api);

  effect(() => {
    const bid = props.blockId;
    const reg = props.onRegisterCaretResolver ?? bridge?.onRegisterCaretResolver;
    if (!bid || !reg) return;
    // Registering again after a layout tells the doc that the caret's place changed (or is known at last).
    laidOut();
    return reg(bid, (charOffset: number) => {
      try {
        const pmPos = resolveCaretPmPos(editor.doc, charOffset);
        return normalizeCaretRect(editor.pageCoordsAtPos(pmPos)) ?? normalizeCaretRect(editor.coordsAtPos(pmPos));
      } catch {
        return undefined;
      }
    });
  });

  cleanup(() => {
    disposed = true;
    if (editor.isFocused) {
      editor.blur();
    }
    popupPlugin.dispose();
    submitPlugin.dispose();
    tabPlugin.dispose();
    backspacePlugin.dispose();
    upPlugin.dispose();
    downPlugin.dispose();
    shiftUpPlugin.dispose();
    shiftDownPlugin.dispose();
    undoFallbackPlugin.dispose();
    redoFallbackPlugin.dispose();
    pastePlugin.dispose();
    editor.dispose();
    callbacks.release();
  });

  const showBubble = computed(
    () => (props.showBubbleMenu ?? true) && focused() && props.popupOpen !== true && !selState().empty && selState().to > selState().from,
  );

  const canTurnInto = computed(() => props.turnIntoBlock !== undefined && props.onTurnInto !== undefined);
  const turnIntoOpen = signal(false);
  effect(() => {
    if (!showBubble()) turnIntoOpen.set(false);
  });

  const bubblePlacement = computed((): "top" | "bottom" => {
    if (!showBubble()) return "bottom";
    const sel = selState();
    docRevision();
    let caretLocalY = 0;
    try {
      const coords = normalizeCaretRect(editor.coordsAtPos(sel.from));
      if (coords) caretLocalY = coords.y;
    } catch {
      caretLocalY = 0;
    }
    return computeFormatBarPlacement({
      caretLocalY,
      gapFromPrevBlockBottom: props.gapFromPrevBlockBottom ?? bridge?.getGapFromPrevBlockBottom?.() ?? 0,
    });
  });

  const isBoldActive = computed(() => {
    selState();
    docRevision();
    return editor.isActive("bold");
  });
  const isItalicActive = computed(() => {
    selState();
    docRevision();
    return editor.isActive("italic");
  });
  const isCodeActive = computed(() => {
    selState();
    docRevision();
    return editor.isActive("code");
  });
  const isStrikeActive = computed(() => {
    selState();
    docRevision();
    return editor.isActive("strike");
  });

  return (
    <View ref={(el) => props.hostRef(el)} testID={RICH_INLINE_EDITOR_TEST_ID} class={props.class ?? "w-full min-w-0"}>
      <RichEditor
        testID={props.testID}
        accessibilityLabel={props.accessibilityLabel ?? props.placeholder ?? undefined}
        editor={editor}
        autoFocus={takeFocusOnMount}
        editable={props.editable ?? true}
        placeholder={props.placeholder ?? null}
        showOnlyCurrent={false}
        bubbleMenuPlacement={bubblePlacement()}
        bubbleMenuOffset={6}
        bubbleMenu={
          <If when={showBubble()}>
            <If
              when={turnIntoOpen() ? props.turnIntoBlock : undefined}
              else={
                <FormatBarBox testId={props.blockId ? `doc-format-bar-${props.blockId}` : undefined}>
                  <If when={canTurnInto()}>
                    <View
                      role="button"
                      focusable={false}
                      testID={props.blockId ? `doc-fmt-turn-into-${props.blockId}` : undefined}
                      onPress={() => turnIntoOpen.set(true)}
                      class="h-6 flex-row items-center gap-1 rounded-xs px-1.5 hover:bg-hover"
                    >
                      <Text class="text-xs text-ink">{t("web.note.doc.turnInto")}</Text>
                      <Icon name="choose" size={10} tone="muted" />
                    </View>
                    <View class="mx-0.5 h-3.5 w-px bg-line" />
                  </If>
                  <View
                    role="button"
                    focusable={false}
                    testID={props.blockId ? `doc-fmt-bold-${props.blockId}` : undefined}
                    accessibilityLabel={t("web.note.doc.bold")}
                    tooltip={<Bubble text={`${t("web.note.doc.bold")} (${keymap.label("mod+b")})`} />}
                    onPress={() => api.applyMark("bold")}
                    class={`h-6 min-w-6 items-center justify-center rounded-xs px-1.5 hover:bg-hover ${isBoldActive() ? "bg-selected" : ""}`}
                  >
                    <Text class={`text-xs font-bold ${isBoldActive() ? "text-accent" : "text-ink"}`}>B</Text>
                  </View>
                  <View
                    role="button"
                    focusable={false}
                    testID={props.blockId ? `doc-fmt-italic-${props.blockId}` : undefined}
                    accessibilityLabel={t("web.note.doc.italic")}
                    tooltip={<Bubble text={`${t("web.note.doc.italic")} (${keymap.label("mod+i")})`} />}
                    onPress={() => api.applyMark("italic")}
                    class={`h-6 min-w-6 items-center justify-center rounded-xs px-1.5 hover:bg-hover ${isItalicActive() ? "bg-selected" : ""}`}
                  >
                    <Text class={`text-xs italic ${isItalicActive() ? "text-accent" : "text-ink"}`}>I</Text>
                  </View>
                  <View
                    role="button"
                    focusable={false}
                    testID={props.blockId ? `doc-fmt-strike-${props.blockId}` : undefined}
                    accessibilityLabel={t("web.note.doc.strike")}
                    tooltip={<Bubble text={`${t("web.note.doc.strike")} (${keymap.label("mod+shift+s")})`} />}
                    onPress={() => api.applyMark("strike")}
                    class={`h-6 min-w-6 items-center justify-center rounded-xs px-1.5 hover:bg-hover ${isStrikeActive() ? "bg-selected" : ""}`}
                  >
                    <Text class={`text-xs line-through ${isStrikeActive() ? "text-accent" : "text-ink"}`}>S</Text>
                  </View>
                  <View
                    role="button"
                    focusable={false}
                    testID={props.blockId ? `doc-fmt-code-${props.blockId}` : undefined}
                    accessibilityLabel={t("web.note.doc.inlineCode")}
                    tooltip={<Bubble text={`${t("web.note.doc.inlineCode")} (${keymap.label("mod+e")})`} />}
                    onPress={() => api.applyMark("code")}
                    class={`h-6 min-w-6 items-center justify-center rounded-xs px-1.5 hover:bg-hover ${isCodeActive() ? "bg-selected" : ""}`}
                  >
                    <Icon name="terminal" size={13} tone={isCodeActive() ? "accent" : "ink"} />
                  </View>
                  <View class="mx-0.5 h-3.5 w-px bg-line" />
                  <View
                    role="button"
                    focusable={false}
                    testID={props.blockId ? `doc-fmt-link-${props.blockId}` : undefined}
                    accessibilityLabel={t("web.note.doc.link")}
                    tooltip={<Bubble text={t("web.note.doc.link")} />}
                    onPress={() => api.insertText("[[")}
                    class="h-6 items-center justify-center rounded-xs px-1.5 hover:bg-hover"
                  >
                    <Icon name="link" size={13} tone="accent" />
                  </View>
                </FormatBarBox>
              }
            >
              {(block) => (
                <FormatBarBox column testId={props.blockId ? `doc-fmt-turn-into-menu-${props.blockId}` : undefined}>
                  <View
                    role="button"
                    focusable={false}
                    testID={props.blockId ? `doc-fmt-turn-into-back-${props.blockId}` : undefined}
                    onPress={() => turnIntoOpen.set(false)}
                    class="h-6 flex-row items-center gap-1.5 rounded-xs px-1.5 hover:bg-hover"
                  >
                    <Icon name="back" size={11} tone="muted" />
                    <Text class="text-2xs font-semibold text-faint">{t("web.note.doc.turnInto")}</Text>
                  </View>
                  <Each of={FORMAT_BAR_TURN_INTO_OPTIONS} key={(opt) => opt.key}>
                    {(opt) => {
                      const active = computed(() => isTurnIntoActive(block(), opt()));
                      return (
                        <View
                          role="button"
                          focusable={false}
                          testID={props.blockId ? `doc-fmt-turn-into-${opt().key}-${props.blockId}` : undefined}
                          accessibilityState={{ selected: active() }}
                          onPress={() => {
                            turnIntoOpen.set(false);
                            if (active()) return;
                            props.onTurnInto?.(turnBlockInto(block(), opt().type, { headingLevel: opt().headingLevel }));
                          }}
                          class={`h-7 flex-row items-center gap-2 rounded-xs px-1.5 hover:bg-hover ${active() ? "bg-selected" : ""}`}
                        >
                          <Icon name={opt().icon} size={13} tone={active() ? "accent" : "muted"} />
                          <Text class="min-w-0 flex-1 truncate text-xs text-ink">{slashCommandLabel(opt().key)}</Text>
                          <If when={active()}>
                            <Icon name="check" size={12} tone="accent" />
                          </If>
                        </View>
                      );
                    }}
                  </Each>
                </FormatBarBox>
              )}
            </If>
          </If>
        }
        classes={{
          root: "w-full min-w-0",
          content: props.contentClass ?? RICH_INLINE_CONTENT_CLASS,
          placeholder: "text-faint",
          caret: "bg-accent",
          selection: "bg-water/15",
          nodes: {
            paragraph: props.textClass ?? RICH_INLINE_TEXT_CLASS,
            vvRef: RICH_INLINE_REF_CLASS,
          },
          marks: RICH_INLINE_MARK_CLASSES,
        }}
        onContentSizeChange={callbacks.wrap(() => {
          laidOut.set(untracked(laidOut) + 1);
        }, undefined)}
        onChange={callbacks.wrap(() => {
          handleDocChange();
        }, undefined)}
        onSelectionChange={callbacks.wrap((ev: { readonly selection: RichEditorSelection }) => {
          selState.set(ev.selection);
          // Only a press on a reference selects it as a node; arrow keys move past it as text.
          if (ev.selection.kind === "node") {
            const pressed = editor.nodeAt(ev.selection.from);
            if (pressed?.type === "vvRef") {
              editor.run(setTextSelection(ev.selection.to));
              openRef(pressed.attrs ?? {});
              return;
            }
          }
          const ctx = buildCaretContext(editor.doc, ev.selection);
          syncCaptureFlags(ctx);
          props.onSelectionChange?.(ctx);
          if (untracked(focused)) {
            emitTelemetry(ctx);
          }
        }, undefined)}
        onFocus={callbacks.wrap(() => {
          focused.set(true);
          if (pendingCaretTarget !== undefined) {
            const target = pendingCaretTarget;
            pendingCaretTarget = undefined;
            const targetPos = resolveCaretPmPos(editor.doc, target);
            editor.run(setTextSelection(targetPos));
          }
          const ctx = buildCaretContext(editor.doc, editor.selection);
          syncCaptureFlags(ctx);
          props.onFocus?.();
          emitTelemetry(ctx);
        }, undefined)}
        onBlur={callbacks.wrap(() => {
          focused.set(false);
          const ctx = buildCaretContext(editor.doc, editor.selection);
          syncCaptureFlags(ctx);
          props.onBlur?.();
        }, undefined)}
      />
    </View>
  );
}

/** An editor costs a native session, so a doc keeps only the ones in use. */
export function RichInlineField(props: RichInlineFieldProps) {
  const bridge = useContext(RichInlineBlockBridgeContext);
  const editing = signal(untracked(() => props.autoFocus === true));
  const nativeFocused = signal(false);
  let initialCaret: CaretTarget | undefined;
  let editorApi: RichInlineFieldRef | undefined;
  let hostRef: ViewRef | undefined;
  let handledFocusSeq = 0;
  let hadFocus = false;

  const focusAt = (caret?: CaretTarget) => {
    if (editorApi !== undefined) {
      editing.set(true);
      editorApi.focus(caret);
      return;
    }
    initialCaret = caret;
    editing.set(true);
  };

  effect(() => {
    const req = props.focusRequest;
    if (!req || !props.blockId || req.blockId !== props.blockId || req.seq === handledFocusSeq) return;
    handledFocusSeq = req.seq;
    focusAt(req.caret);
  });

  effect(() => {
    const blockId = props.blockId;
    if (blockId === undefined || props.popupOpen !== true) return;
    bridge?.onPopupOpen?.(blockId, true);
    return () => bridge?.onPopupOpen?.(blockId, false);
  });

  const unused = computed(() => editing() && !nativeFocused() && props.popupOpen !== true);
  effect(() => {
    if (!unused()) return;
    const timer = setTimeout(
      () => {
        hadFocus = false;
        editing.set(false);
      },
      hadFocus ? EDITOR_RELEASE_MS : EDITOR_FOCUS_WAIT_MS,
    );
    return () => clearTimeout(timer);
  });

  effect(() => {
    if (!editing()) editorApi = undefined;
  });
  const remoteCaret = computed(() => bridge?.hasRemoteCaret?.() === true);
  // A view ref that outlives its view keeps the dropped editor's native view alive, and that view goes on
  // taking keys (Enter never reaches the field focused next).
  cleanup(() => {
    editorApi = undefined;
    hostRef = undefined;
  });

  const api: RichInlineFieldRef = {
    focus: focusAt,
    blur: () => editorApi?.blur(),
    applyMark: (mark) => editorApi?.applyMark(mark),
    insertText: (text) => editorApi?.insertText(text),
    insertVvRef: (attrs, trailingSpace) => editorApi?.insertVvRef(attrs, trailingSpace),
    replaceRangeWithVvRef: (pmFrom, pmTo, attrs, trailingSpace) => editorApi?.replaceRangeWithVvRef(pmFrom, pmTo, attrs, trailingSpace),
    deleteRangeAndSync: (pmFrom, pmTo) => (editorApi !== undefined ? editorApi.deleteRangeAndSync(pmFrom, pmTo) : props.value),
  };
  props.ref?.(api);

  const lineHeightPx = () => props.lineHeightPx ?? 24;
  useVdpNode({
    testId: untracked(() => props.testID),
    role: "textbox",
    text: () => props.value,
    getRef: () => hostRef,
    getFocused: () => nativeFocused(),
    getLineCount: (bounds) => {
      if (bounds !== undefined && bounds.height > 0) {
        return Math.max(1, Math.round(bounds.height / lineHeightPx()));
      }
      return Math.max(1, props.value.split("\n").length);
    },
    onPress: () => {
      props.onFocus?.();
      focusAt("end");
    },
  });

  return (
    <If
      when={editing()}
      else={
        <RichInlineRead
          testID={props.testID}
          accessibilityLabel={props.accessibilityLabel}
          value={props.value}
          placeholder={props.placeholder}
          notes={props.notes}
          issues={props.issues}
          class={props.class}
          contentClass={props.contentClass}
          textClass={props.textClass}
          hostRef={(el) => {
            hostRef = el;
          }}
          overlay={
            // Only an editor knows where a caret offset sits. It lies unseen over the text and takes no
            // press: swapping the pressable view when a collaborator's caret arrives loses the user's
            // press or key in flight.
            <If when={remoteCaret()}>
              <RichInlineEditor
                ref={() => {}}
                hostRef={() => {}}
                takeFocus={false}
                editable={false}
                showBubbleMenu={false}
                testID={`${props.testID}-caret-probe`}
                blockId={props.blockId}
                value={props.value}
                notes={props.notes}
                issues={props.issues}
                class="pointer-events-none absolute inset-0 opacity-0"
                contentClass={props.contentClass}
                textClass={props.textClass}
                onUpdate={() => {}}
                onRegisterCaretResolver={props.onRegisterCaretResolver}
              />
            </If>
          }
          onPressText={focusAt}
          onOpenNote={props.onOpenNote}
          onOpenIssue={props.onOpenIssue}
        />
      }
    >
      <RichInlineEditor
        ref={(editor) => {
          editorApi = editor;
        }}
        hostRef={(el) => {
          hostRef = el;
        }}
        takeFocus={untracked(editing)}
        initialCaret={initialCaret}
        testID={props.testID}
        blockId={props.blockId}
        accessibilityLabel={props.accessibilityLabel}
        value={props.value}
        placeholder={props.placeholder}
        editable={props.editable}
        notes={props.notes}
        issues={props.issues}
        popupOpen={props.popupOpen}
        showBubbleMenu={props.showBubbleMenu}
        turnIntoBlock={props.turnIntoBlock}
        onTurnInto={props.onTurnInto}
        gapFromPrevBlockBottom={props.gapFromPrevBlockBottom}
        enterBehavior={props.enterBehavior}
        lineHeightPx={props.lineHeightPx}
        class={props.class}
        contentClass={props.contentClass}
        textClass={props.textClass}
        onUpdate={props.onUpdate}
        onSplit={props.onSplit}
        onEnter={props.onEnter}
        onSubmit={props.onSubmit}
        onTab={props.onTab}
        onMergeBackward={props.onMergeBackward}
        onFocusAdjacent={props.onFocusAdjacent}
        onExtendSelection={props.onExtendSelection}
        onPasteMarkdownBlocks={props.onPasteMarkdownBlocks}
        onUndoFallback={props.onUndoFallback}
        onRedoFallback={props.onRedoFallback}
        onRegisterCaretResolver={props.onRegisterCaretResolver}
        onCapturedPopupKey={props.onCapturedPopupKey}
        onSelectionChange={props.onSelectionChange}
        onFocus={() => {
          hadFocus = true;
          nativeFocused.set(true);
          props.onFocus?.();
        }}
        onBlur={() => {
          nativeFocused.set(false);
          props.onBlur?.();
        }}
        onOpenNote={props.onOpenNote}
        onOpenIssue={props.onOpenIssue}
        onEditorTelemetry={props.onEditorTelemetry}
      />
    </If>
  );
}

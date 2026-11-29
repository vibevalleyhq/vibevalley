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
  type RichNodeViewProps,
  type RichNodeJSON,
  type RichSelectionJSON,
} from "nsh/base";

import { t } from "@vibevalley/i18n";
import type { DocBlock, Issue, IssueId, Note, NoteId } from "@vibevalley/protocol";
import { issueId, noteId } from "@vibevalley/protocol/schema";

import { hasOpenModal } from "../../../design/Dialog";
import { Icon } from "../../../design/Icon";
import { Dot } from "../../../design/Tag";
import { Bubble } from "../../../design/Tip";
import { useTimeout } from "../../../infra/base/timer";
import { createContext, useContext } from "../../../infra/solid";
import { useVdpNode } from "../../../infra/vdpProbe";
import type { BlockEditorCaretRect, BlockEditorTelemetryPatch, FocusRequest } from "./blockEditorShared";
import {
  computeFormatBarPlacement,
  FORMAT_BAR_TURN_INTO_OPTIONS,
  isTurnIntoActive,
  ISSUE_STATUS_DOT_TONE,
  parseMarkdownToBlocks,
  resolveIssueRef,
  shouldAutoSplitPasteMarkdown,
  slashCommandLabel,
  turnBlockInto,
} from "./docOps";
import { createEditorCallbackRelease } from "./editorCallbacks";
import { createVvRefNode, markdownToRichDoc, richDocToMarkdown, splitRichDocToParagraphMarkdowns, type VvRefAttrs } from "./richInlineCodec";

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
  readonly onRegisterCaretResolver?: ((blockId: string, resolver: ((charOffset: number) => BlockEditorCaretRect | undefined) | undefined) => void) | undefined;
  readonly onExtendSelection?: ((blockId: string, dir: "prev" | "next") => void) | undefined;
  readonly onUndoFallback?: (() => boolean) | undefined;
  readonly onRedoFallback?: (() => boolean) | undefined;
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

export function RichInlineField(props: {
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
  readonly onRegisterCaretResolver?: ((blockId: string, resolver: ((charOffset: number) => BlockEditorCaretRect | undefined) | undefined) => void) | undefined;
  readonly onCapturedPopupKey?: ((key: string) => void) | undefined;
  readonly onSelectionChange?: ((ctx: RichInlineCaretContext) => void) | undefined;
  readonly onFocus?: (() => void) | undefined;
  readonly onBlur?: (() => void) | undefined;
  readonly onOpenNote?: ((id: NoteId) => void) | undefined;
  readonly onOpenIssue?: ((id: IssueId) => void) | undefined;
  readonly onEditorTelemetry?: ((patch: BlockEditorTelemetryPatch) => void) | undefined;
}) {
  const bridge = useContext(RichInlineBlockBridgeContext);
  const initialMarkdown = untracked(() => props.value);
  let lastKnownMarkdown = initialMarkdown;
  let handledFocusSeq = 0;
  let pendingCaretTarget: "start" | "end" | number | undefined = untracked(() =>
    props.focusRequest !== undefined && props.focusRequest.blockId === props.blockId ? props.focusRequest.caret : undefined,
  );
  const autoFocusOnMount = untracked(
    () => props.autoFocus === true || (props.focusRequest !== undefined && props.blockId !== undefined && props.focusRequest.blockId === props.blockId),
  );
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
      props.onTab?.(key === "Shift-Tab");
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

  const vvRefNodeView = callbacks.wrap((nodeProps: RichNodeViewProps): JSX.Element => {
    const attrs = computed(() => nodeProps.node.attrs as Partial<VvRefAttrs>);
    const kind = computed(() => attrs().kind ?? "issueNumber");
    const refId = computed(() => attrs().id ?? "");
    const isEmbed = computed(() => Boolean(attrs().embed));
    const resolvedNote = computed(() => {
      if (kind() !== "note") return undefined;
      return (props.notes ?? []).find((n) => n.id === refId());
    });
    const resolvedIssue = computed(() => {
      if (kind() === "note") return undefined;
      return resolveIssueRef(props.issues ?? [], refId());
    });
    const pillTestId = computed(() => {
      if (kind() === "note") return `doc-inline-note-${refId()}`;
      const iss = resolvedIssue();
      if (kind() === "issue" && iss) return `doc-inline-issue-${iss.number}`;
      return `doc-inline-issue-${refId()}`;
    });
    const displayLabel = computed(() => {
      const attrLabel = attrs().label;
      const customLabel = typeof attrLabel === "string" && attrLabel.length > 0 ? attrLabel : undefined;
      if (kind() === "note") {
        const note = resolvedNote();
        const title = note?.title ?? customLabel ?? refId();
        return isEmbed() ? `! ${title}` : title;
      }
      const iss = resolvedIssue();
      if (iss) {
        return `${isEmbed() ? "! " : ""}#${iss.number} ${iss.title}`;
      }
      const fallback = customLabel ?? `#${refId()}`;
      return isEmbed() ? `! ${fallback}` : fallback;
    });
    return (
      <View
        role="button"
        testID={pillTestId()}
        onPress={() => {
          if (kind() === "note") {
            props.onOpenNote?.(noteId(refId()));
            return;
          }
          const iss = resolvedIssue();
          if (iss) {
            props.onOpenIssue?.(iss.id);
          } else if (kind() === "issue") {
            props.onOpenIssue?.(issueId(refId()));
          }
        }}
        class={`mx-0.5 max-w-64 flex-row items-center gap-1 overflow-hidden rounded-sm border px-1.5 py-px align-middle ${
          nodeProps.selected ? "border-accent bg-selected" : "border-line bg-side hover:border-faint hover:bg-hover"
        }`}
      >
        <If
          when={kind() === "note"}
          else={
            <If when={resolvedIssue()} else={<Icon name="issues" size={11} tone="accent" />}>
              {(found) => <Dot tone={ISSUE_STATUS_DOT_TONE[found().status]} size={8} ring={false} />}
            </If>
          }
        >
          <Icon name="notes" size={11} tone="accent" />
        </If>
        <Text class="min-w-0 shrink truncate text-xs font-medium text-ink">{displayLabel()}</Text>
      </View>
    );
  }, null);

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
      },
    },
    addNodeView: () => vvRefNodeView,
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
      return markdownToRichDoc(rawMarkdown);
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
    tabPlugin.capturing = isFocused && !isOpen && props.onTab !== undefined;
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
    tabPlugin.capturing = isFocused && !isOpen && props.onTab !== undefined;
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

  const focusWithCaret = (caret?: "start" | "end" | number) => {
    pendingCaretTarget = caret;
    queueMicrotask(() => {
      if (hasOpenModal()) return;
      focused.set(true);
      editor.focus();
      const targetPos = resolveCaretPmPos(editor.doc, caret);
      editor.run(setTextSelection(targetPos));
      const ctx = buildCaretContext(editor.doc, editor.selection);
      syncCaptureFlags(ctx);
      emitTelemetry(ctx);
    });
    focusRetryTimer(() => {
      if (hasOpenModal() || editor.isFocused) return;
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

  effect(() => {
    const req = props.focusRequest;
    if (!req || !props.blockId || req.blockId !== props.blockId || req.seq === handledFocusSeq) return;
    handledFocusSeq = req.seq;
    focusWithCaret(req.caret);
  });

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
      const content: RichNodeJSON[] = [createVvRefNode(attrs)];
      if (trailingSpace) content.push({ type: "text", text: " " });
      editor.focus();
      editor.run(insertContentAt(normalizeSelection(editor.selection).to, content, { updateSelection: true }));
      handleDocChange();
    },
    replaceRangeWithVvRef: (pmFrom, pmTo, attrs, trailingSpace = true) => {
      const content: RichNodeJSON[] = [createVvRefNode(attrs)];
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

  let wrapRef: ViewRef | undefined;
  const lineHeightPx = () => props.lineHeightPx ?? 24;
  const vdpTestId = untracked(() => props.testID);
  if (vdpTestId !== undefined) {
    useVdpNode({
      testId: vdpTestId,
      role: "textbox",
      text: () => props.value,
      getRef: () => wrapRef,
      getFocused: () => focused(),
      getLineCount: (bounds) => {
        if (bounds !== undefined && bounds.height > 0) {
          return Math.max(1, Math.round(bounds.height / lineHeightPx()));
        }
        return Math.max(1, props.value.split("\n").length);
      },
      onPress: () => {
        props.onFocus?.();
        api.focus("end");
      },
    });
  }

  props.ref?.(api);

  effect(() => {
    const bid = props.blockId;
    const reg = props.onRegisterCaretResolver ?? bridge?.onRegisterCaretResolver;
    if (!bid || !reg) return;
    reg(bid, (charOffset: number) => {
      try {
        const pmPos = resolveCaretPmPos(editor.doc, charOffset);
        return normalizeCaretRect(editor.pageCoordsAtPos(pmPos)) ?? normalizeCaretRect(editor.coordsAtPos(pmPos));
      } catch {
        return undefined;
      }
    });
    return () => reg(bid, undefined);
  });

  cleanup(() => {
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
    <View
      ref={(el) => {
        wrapRef = el;
      }}
      class={props.class ?? "w-full min-w-0"}
    >
      <RichEditor
        testID={props.testID}
        accessibilityLabel={props.accessibilityLabel ?? props.placeholder ?? undefined}
        editor={editor}
        autoFocus={autoFocusOnMount}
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
                            props.onTurnInto?.(turnBlockInto(block(), opt().type, { headingLevel: opt().headingLevel, listOrdered: opt().listOrdered }));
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
          content: props.contentClass ?? "px-0 py-0",
          placeholder: "text-faint",
          caret: "bg-accent",
          selection: "bg-water/15",
          nodes: {
            paragraph: props.textClass ?? "w-full min-w-0 text-sm leading-6 text-ink",
          },
          marks: {
            bold: "font-bold",
            italic: "italic",
            strike: "line-through",
            code: "rounded-xs border border-line/70 bg-side px-1 py-px font-mono text-xs text-ink",
            link: "text-accent underline",
          },
        }}
        onChange={callbacks.wrap(() => {
          handleDocChange();
        }, undefined)}
        onSelectionChange={callbacks.wrap((ev: { readonly selection: RichEditorSelection }) => {
          selState.set(ev.selection);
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

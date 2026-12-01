import { cleanup, computed, effect, signal, untracked, windowSize, type ViewRef } from "nsh";

import type { DocBlock } from "@vibevalley/protocol";

import { createDefaultBlock, detectSlashTrigger, filterSlashCommands, makeBlockId, type SlashCommandItem, stripSlashTrigger } from "./docOps";
import type { RichInlineCaretContext, RichInlineFieldRef } from "./RichInlineField";
import { SlashMenu } from "./SlashMenu";

const CLOSED_CARET: RichInlineCaretContext = {
  plainBeforeCaret: "",
  pmFrom: 1,
  pmTo: 1,
  pmPositions: [],
  selectionEmpty: true,
  onFirstLine: true,
  onLastLine: true,
  atStart: true,
  atEnd: true,
};

export interface InlineSlashOptions {
  readonly blockId: () => string;
  /** The text the field edits. */
  readonly text: () => string;
  readonly focused: () => boolean;
  /** The block's text with the `/query` taken out. */
  readonly onText: (cleaned: string) => void;
  /** Turns the block into the chosen one (same id); left out where the block must stay what it is (a callout's body). */
  readonly onReplace?: ((created: DocBlock) => void) | undefined;
  readonly onInsertAfter: (created: DocBlock) => void;
  /** Another menu of the same field is open (the prose block's link menu): the field hands its keys to the menus. */
  readonly alsoOpen?: (() => boolean) | undefined;
  /** The "AI image" item: opens the generator below this block; false where there is none, and a block is inserted. */
  readonly onRequestAiImage?: (() => boolean) | undefined;
}

/**
 * The `/` command menu of one text field: a `/query` typed before the caret opens it; a pick turns an otherwise empty
 * block into the chosen block, or inserts the chosen block below and keeps the text.
 *
 * Spread `field` onto the `RichInlineField` and render `menu()` inside the block's `relative` box.
 */
export function useInlineSlash(opts: InlineSlashOptions) {
  const caret = signal<RichInlineCaretContext>({ ...CLOSED_CARET, plainBeforeCaret: untracked(opts.text) });
  const nativeFocused = signal(false);
  const dismissedAt = signal<string | undefined>(undefined);
  const placement = signal<"bottom" | "top">("bottom");
  let fieldRef: RichInlineFieldRef | undefined;
  let anchorRef: ViewRef | undefined;
  // A view ref that outlives its view keeps the native views below it alive, and a dropped editor among them goes on
  // taking keys.
  cleanup(() => {
    fieldRef = undefined;
    anchorRef = undefined;
  });

  const caretKey = (ctx: RichInlineCaretContext) => `${ctx.plainBeforeCaret}@${ctx.pmTo}`;
  const dismissed = (ctx: RichInlineCaretContext) => dismissedAt() === caretKey(ctx);

  const editing = computed(() => nativeFocused() || opts.focused());
  const trigger = computed(() => {
    if (!editing()) return undefined;
    const ctx = caret();
    const hit = detectSlashTrigger(ctx.plainBeforeCaret, ctx.plainBeforeCaret.length);
    return hit !== undefined && !dismissed(ctx) ? hit : undefined;
  });

  const popupOpen = computed(() => trigger() !== undefined || opts.alsoOpen?.() === true);

  effect(() => {
    if (!popupOpen()) {
      placement.set("bottom");
      return;
    }
    void anchorRef?.measure().then((measured) => {
      if (!measured) return;
      const bottom = measured.pagePosition.y + measured.bounds.size.height;
      const spaceBelow = windowSize().height - bottom;
      const spaceAbove = measured.pagePosition.y;
      placement.set(spaceBelow < 320 && spaceAbove > spaceBelow ? "top" : "bottom");
    });
  });

  const dismiss = () => dismissedAt.set(caretKey(untracked(caret)));

  const select = (item: SlashCommandItem) => {
    const trig = untracked(trigger);
    const ctx = untracked(caret);
    const text = untracked(opts.text);
    let cleaned = text;
    if (trig) {
      const pmFrom = ctx.pmPositions[trig.triggerIndex];
      cleaned =
        pmFrom !== undefined && fieldRef
          ? fieldRef.deleteRangeAndSync(pmFrom, ctx.pmTo)
          : stripSlashTrigger(ctx.plainBeforeCaret, trig.triggerIndex, ctx.plainBeforeCaret.length);
    }
    if (item.action === "aiImage" && opts.onRequestAiImage?.() === true) {
      if (cleaned !== text) opts.onText(cleaned);
      return;
    }
    const replace = cleaned === "" ? opts.onReplace : undefined;
    if (replace !== undefined) {
      replace(createDefaultBlock(item.type, { id: untracked(opts.blockId), headingLevel: item.headingLevel }));
      return;
    }
    if (cleaned !== text) opts.onText(cleaned);
    opts.onInsertAfter(createDefaultBlock(item.type, { id: makeBlockId(), headingLevel: item.headingLevel }));
  };

  const onCapturedPopupKey = (key: string) => {
    if (key === "Escape") {
      dismiss();
      return;
    }
    if ((key === "Enter" || key === "Tab") && untracked(trigger) !== undefined) {
      const first = filterSlashCommands(untracked(trigger)?.query ?? "").at(0);
      if (first !== undefined) select(first);
    }
  };

  return {
    caret,
    editing,
    /** Whether Escape closed the menus at this caret. */
    dismissed,
    trigger,
    popupOpen,
    placement,
    dismiss,
    /** Call from the field's `onUpdate`: a new keystroke reopens a dismissed menu. */
    noteInput: (ctx: RichInlineCaretContext) => {
      caret.set(ctx);
      if (untracked(dismissedAt) !== undefined) dismissedAt.set(undefined);
    },
    anchorRef: (el: ViewRef) => {
      anchorRef = el;
    },
    field: {
      ref: (api: RichInlineFieldRef) => {
        fieldRef = api;
      },
      onSelectionChange: (ctx: RichInlineCaretContext) => {
        const prev = untracked(caret);
        if (prev.pmFrom === ctx.pmFrom && prev.pmTo === ctx.pmTo && prev.plainBeforeCaret === ctx.plainBeforeCaret) return;
        caret.set(ctx);
      },
      onCapturedPopupKey,
    },
    focus: (on: boolean) => nativeFocused.set(on),
    fieldRef: () => fieldRef,
    menu: (testID: string) => (
      <SlashMenu open={trigger() !== undefined} query={trigger()?.query ?? ""} placement={placement()} testID={testID} onSelect={select} onClose={dismiss} />
    ),
  };
}

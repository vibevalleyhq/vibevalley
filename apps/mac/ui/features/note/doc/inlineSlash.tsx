import { cleanup, computed, effect, signal, Text, untracked, View, type JSX, type ViewRef } from "nsh";
import { MenuItem } from "nsh/base";

import type { DocBlock, Issue, IssueId, Note, NoteId } from "@vibevalley/protocol";
import type { ThemeTone } from "@vibevalley/ui/components";

import { Icon } from "../../../design/Icon";
import type { IconName } from "../../../design/icons";
import { menuRowClass } from "../../../design/MenuRow";
import { readViewport } from "../../../infra/base/viewport";
import type { BlockEditorTelemetryPatch, FocusRequest } from "./blockEditorShared";
import { createDefaultBlock, detectSlashTrigger, filterSlashCommands, makeBlockId, type SlashCommandItem, stripSlashTrigger } from "./docOps";
import { RichInlineField, type RichInlineCaretContext, type RichInlineFieldRef } from "./RichInlineField";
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

/** Shared menu row for block gutter, table context, and column menus. */
export function DocMenuItem(props: {
  readonly testID?: string | undefined;
  readonly icon: IconName;
  readonly iconSize?: 12 | 13 | undefined;
  readonly iconTone?: ThemeTone | undefined;
  readonly label: string;
  readonly danger?: boolean | undefined;
  readonly checked?: boolean | undefined;
  readonly onSelect: () => void;
}) {
  return (
    <MenuItem
      testID={props.testID}
      onSelect={props.onSelect}
      class={props.danger === true ? "h-7 flex-row items-center gap-2 rounded-md px-2 hover:bg-bad-soft focus:bg-bad-soft" : menuRowClass}
    >
      <Icon name={props.icon} size={props.iconSize ?? 13} tone={props.danger === true ? "berry" : (props.iconTone ?? "muted")} />
      <Text class={`min-w-0 flex-1 truncate text-xs ${props.danger === true ? "text-berry" : "text-ink"}`}>{props.label}</Text>
      <If when={props.checked}>
        <Icon name="check" size={12} tone="accent" />
      </If>
    </MenuItem>
  );
}

/** Shared props for inline-editable block views (heading, todo, list item, quote). */
export interface InlineBlockViewProps<B extends DocBlock> {
  readonly block: B;
  readonly notes?: readonly Note[] | undefined;
  readonly issues?: readonly Issue[] | undefined;
  readonly focused: boolean;
  readonly focusRequest?: FocusRequest | undefined;
  readonly onFocus: () => void;
  readonly onFocusAdjacent?: ((dir: "prev" | "next") => void) | undefined;
  readonly onMergeBackward?: (() => void) | undefined;
  readonly onUpdate: (next: B) => void;
  readonly onReplace: (next: DocBlock) => void;
  readonly onInsertAfter: (newBlock: DocBlock) => void;
  readonly onOpenNote?: ((id: NoteId) => void) | undefined;
  readonly onOpenIssue?: ((id: IssueId) => void) | undefined;
  readonly onEditorTelemetry?: ((patch: BlockEditorTelemetryPatch) => void) | undefined;
}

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
      const spaceBelow = readViewport().height - bottom;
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

/** Shared single-line/multi-line `RichInlineField` + `/` menu box used by heading, todo, list-item, and quote blocks. */
export function SlashInlineField(props: {
  readonly blockId: string;
  readonly value: string;
  readonly placeholder: string;
  readonly accessibilityLabel?: string | undefined;
  readonly wrapperTestID?: string | undefined;
  readonly wrapperClass?: string | undefined;
  readonly inputTestID?: string | undefined;
  readonly contentClass?: string | undefined;
  readonly textClass: string;
  readonly lineHeightPx?: number | undefined;
  readonly notes?: readonly Note[] | undefined;
  readonly issues?: readonly Issue[] | undefined;
  readonly focused: boolean;
  readonly sendFocusedToField?: boolean | undefined;
  readonly focusRequest?: FocusRequest | undefined;
  readonly onFocus: () => void;
  readonly onFocusAdjacent?: ((dir: "prev" | "next") => void) | undefined;
  readonly onMergeBackward?: (() => void) | undefined;
  readonly onSplit?: ((beforeMarkdown: string, afterMarkdown: string) => void) | undefined;
  readonly onText: (nextText: string) => void;
  readonly onReplace?: ((next: DocBlock) => void) | undefined;
  readonly onInsertAfter: (next: DocBlock) => void;
  readonly onOpenNote?: ((id: NoteId) => void) | undefined;
  readonly onOpenIssue?: ((id: IssueId) => void) | undefined;
  readonly onEditorTelemetry?: ((patch: BlockEditorTelemetryPatch) => void) | undefined;
  readonly children?: JSX.Element | undefined;
}) {
  const hasReplace = untracked(() => props.onReplace !== undefined);
  const slash = useInlineSlash({
    blockId: () => props.blockId,
    text: () => props.value,
    focused: () => props.focused,
    onText: (text) => props.onText(text),
    onReplace: hasReplace ? (next) => props.onReplace?.(next) : undefined,
    onInsertAfter: (next) => props.onInsertAfter(next),
  });
  return (
    <View ref={slash.anchorRef} testID={props.wrapperTestID} class={props.wrapperClass ?? "relative min-w-0 flex-1"}>
      <RichInlineField
        ref={slash.field.ref}
        testID={props.inputTestID ?? `doc-block-input-${props.blockId}`}
        blockId={props.blockId}
        accessibilityLabel={props.accessibilityLabel ?? (props.value || props.placeholder)}
        value={props.value}
        placeholder={props.placeholder}
        notes={props.notes}
        issues={props.issues}
        focused={props.sendFocusedToField === false ? undefined : props.focused}
        focusRequest={props.focusRequest}
        lineHeightPx={props.lineHeightPx}
        contentClass={props.contentClass}
        textClass={props.textClass}
        popupOpen={slash.popupOpen()}
        onFocus={() => {
          slash.focus(true);
          props.onFocus();
        }}
        onBlur={() => slash.focus(false)}
        onSelectionChange={slash.field.onSelectionChange}
        onCapturedPopupKey={slash.field.onCapturedPopupKey}
        onUpdate={(nextText, ctx) => {
          slash.noteInput(ctx);
          props.onText(nextText);
        }}
        onSplit={
          props.onSplit
            ? (before, after) => {
                if (!untracked(slash.popupOpen)) props.onSplit?.(before, after);
              }
            : undefined
        }
        onMergeBackward={props.onMergeBackward}
        onFocusAdjacent={props.onFocusAdjacent}
        onOpenNote={props.onOpenNote}
        onOpenIssue={props.onOpenIssue}
        onEditorTelemetry={props.onEditorTelemetry}
      />
      {slash.menu(`doc-slash-menu-${props.blockId}`)}
      {props.children}
    </View>
  );
}

import { untracked, View, type ViewRef } from "nsh";

import { t } from "@vibevalley/i18n";
import type { DocBlock, Issue, IssueId, Note, NoteId } from "@vibevalley/protocol";

import { Checkbox } from "../../../design/Checkbox";
import { useVdpNode } from "../../../infra/vdpProbe";
import { type BlockEditorTelemetryPatch, type FocusRequest, headingTextClass } from "./blockEditorShared";
import { makeBlockId } from "./docOps";
import { useInlineSlash } from "./inlineSlash";
import { RichInlineField } from "./RichInlineField";

type HeadingBlockData = Extract<DocBlock, { type: "heading" }>;
type TodoBlockData = Extract<DocBlock, { type: "todo" }>;

export function HeadingBlockView(props: {
  readonly block: HeadingBlockData;
  /** It repeats the note's title: one quiet line instead of a second title. */
  readonly echoesTitle?: boolean | undefined;
  readonly notes?: readonly Note[] | undefined;
  readonly issues?: readonly Issue[] | undefined;
  readonly focused: boolean;
  readonly focusRequest?: FocusRequest | undefined;
  readonly onFocus: () => void;
  readonly onFocusAdjacent?: ((dir: "prev" | "next") => void) | undefined;
  readonly onSplit?: ((selStart: number, selEnd: number) => void) | undefined;
  readonly onMergeBackward?: (() => void) | undefined;
  readonly onUpdate: (next: HeadingBlockData) => void;
  /** Turns the heading into another block (a `/` pick on an empty heading). */
  readonly onReplace: (next: DocBlock) => void;
  readonly onInsertAfter: (newBlock: DocBlock) => void;
  readonly onOpenNote?: ((id: NoteId) => void) | undefined;
  readonly onOpenIssue?: ((id: IssueId) => void) | undefined;
  readonly onEditorTelemetry?: ((patch: BlockEditorTelemetryPatch) => void) | undefined;
}) {
  const slash = useInlineSlash({
    blockId: () => props.block.id,
    text: () => props.block.text,
    focused: () => props.focused,
    onText: (text) => props.onUpdate({ ...props.block, text }),
    onReplace: (next) => props.onReplace(next),
    onInsertAfter: (next) => props.onInsertAfter(next),
  });
  return (
    <View ref={slash.anchorRef} testID={`doc-heading-${props.block.id}`} class="relative min-w-0 py-0.5">
      <RichInlineField
        ref={slash.field.ref}
        testID={`doc-block-input-${props.block.id}`}
        blockId={props.block.id}
        accessibilityLabel={props.block.text || t("web.note.doc.headingPlaceholder", { level: props.block.level })}
        value={props.block.text}
        placeholder={t("web.note.doc.headingPlaceholder", { level: props.block.level })}
        notes={props.notes}
        issues={props.issues}
        focused={props.focused}
        focusRequest={props.focusRequest}
        lineHeightPx={props.echoesTitle === true ? 20 : props.block.level === 1 ? 32 : props.block.level === 2 ? 28 : 24}
        textClass={
          props.echoesTitle === true ? "w-full min-w-0 text-sm font-medium text-muted" : `w-full min-w-0 text-ink ${headingTextClass(props.block.level)}`
        }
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
          props.onUpdate({ ...props.block, text: nextText });
        }}
        onSplit={(beforeMd, afterMd) => {
          if (untracked(slash.popupOpen)) return;
          props.onUpdate({ ...props.block, text: beforeMd });
          props.onInsertAfter({ id: makeBlockId(), type: "prose", text: afterMd });
        }}
        onMergeBackward={props.onMergeBackward}
        onFocusAdjacent={props.onFocusAdjacent}
        onOpenNote={props.onOpenNote}
        onOpenIssue={props.onOpenIssue}
        onEditorTelemetry={props.onEditorTelemetry}
      />
      {slash.menu(`doc-slash-menu-${props.block.id}`)}
    </View>
  );
}

export function TodoBlockView(props: {
  readonly block: TodoBlockData;
  readonly notes?: readonly Note[] | undefined;
  readonly issues?: readonly Issue[] | undefined;
  readonly focused: boolean;
  readonly focusRequest?: FocusRequest | undefined;
  readonly onFocus: () => void;
  readonly onFocusAdjacent?: ((dir: "prev" | "next") => void) | undefined;
  readonly onSplit: (beforeMarkdown: string, afterMarkdown: string) => void;
  readonly onMergeBackward?: (() => void) | undefined;
  readonly onUpdate: (next: TodoBlockData) => void;
  /** Turns the item into another block (a `/` pick on an empty item). */
  readonly onReplace: (next: DocBlock) => void;
  readonly onInsertAfter: (newBlock: DocBlock) => void;
  readonly onOpenNote?: ((id: NoteId) => void) | undefined;
  readonly onOpenIssue?: ((id: IssueId) => void) | undefined;
  readonly onEditorTelemetry?: ((patch: BlockEditorTelemetryPatch) => void) | undefined;
}) {
  const slash = useInlineSlash({
    blockId: () => props.block.id,
    text: () => props.block.text,
    focused: () => props.focused,
    onText: (text) => props.onUpdate({ ...props.block, text }),
    onReplace: (next) => props.onReplace(next),
    onInsertAfter: (next) => props.onInsertAfter(next),
  });
  let todoRef: ViewRef | undefined;
  useVdpNode({ testId: `doc-todo-${props.block.id}`, role: "listitem", getRef: () => todoRef });
  return (
    <View
      ref={(el) => {
        todoRef = el;
      }}
      testID={`doc-todo-${props.block.id}`}
      class="min-w-0 flex-row items-start gap-2 py-0"
    >
      <View class="h-6 shrink-0 flex-row items-center">
        <Checkbox
          checked={props.block.checked}
          label={props.block.text || t("web.note.doc.slash.todo.label")}
          testid={`doc-todo-check-${props.block.id}`}
          onChange={(checked) => props.onUpdate({ ...props.block, checked })}
        />
      </View>
      <View ref={slash.anchorRef} class="relative min-w-0 flex-1">
        <RichInlineField
          ref={slash.field.ref}
          testID={`doc-block-input-${props.block.id}`}
          blockId={props.block.id}
          accessibilityLabel={props.block.text || t("web.note.doc.todoPlaceholder")}
          value={props.block.text}
          placeholder={t("web.note.doc.todoPlaceholder")}
          notes={props.notes}
          issues={props.issues}
          focusRequest={props.focusRequest}
          contentClass="px-0 py-0.5"
          textClass={props.block.checked ? "text-sm leading-5 text-faint line-through" : "text-sm leading-5 text-ink"}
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
            props.onUpdate({ ...props.block, text: nextText });
          }}
          onSplit={(before, after) => {
            if (!untracked(slash.popupOpen)) props.onSplit(before, after);
          }}
          onMergeBackward={props.onMergeBackward}
          onFocusAdjacent={props.onFocusAdjacent}
          onOpenNote={props.onOpenNote}
          onOpenIssue={props.onOpenIssue}
          onEditorTelemetry={props.onEditorTelemetry}
        />
        {slash.menu(`doc-slash-menu-${props.block.id}`)}
      </View>
    </View>
  );
}

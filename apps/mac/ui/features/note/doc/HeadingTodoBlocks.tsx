import { View, type ViewRef } from "nsh";

import { t } from "@vibevalley/i18n";
import type { DocBlock, Issue, IssueId, Note, NoteId } from "@vibevalley/protocol";

import { Checkbox } from "../../../design/Checkbox";
import { useVdpNode } from "../../../infra/vdpProbe";
import { type BlockEditorTelemetryPatch, type FocusRequest, headingTextClass } from "./blockEditorShared";
import { makeBlockId } from "./docOps";
import { SlashInlineField } from "./inlineSlash";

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
  return (
    <SlashInlineField
      blockId={props.block.id}
      wrapperTestID={`doc-heading-${props.block.id}`}
      wrapperClass="relative min-w-0 py-0.5"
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
      onFocus={props.onFocus}
      onFocusAdjacent={props.onFocusAdjacent}
      onMergeBackward={props.onMergeBackward}
      onSplit={(beforeMd, afterMd) => {
        props.onUpdate({ ...props.block, text: beforeMd });
        props.onInsertAfter({ id: makeBlockId(), type: "prose", text: afterMd });
      }}
      onText={(text) => props.onUpdate({ ...props.block, text })}
      onReplace={props.onReplace}
      onInsertAfter={props.onInsertAfter}
      onOpenNote={props.onOpenNote}
      onOpenIssue={props.onOpenIssue}
      onEditorTelemetry={props.onEditorTelemetry}
    />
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
      <SlashInlineField
        blockId={props.block.id}
        value={props.block.text}
        placeholder={t("web.note.doc.todoPlaceholder")}
        notes={props.notes}
        issues={props.issues}
        focused={props.focused}
        sendFocusedToField={false}
        focusRequest={props.focusRequest}
        contentClass="px-0 py-0.5"
        textClass={props.block.checked ? "text-sm leading-5 text-faint line-through" : "text-sm leading-5 text-ink"}
        onFocus={props.onFocus}
        onFocusAdjacent={props.onFocusAdjacent}
        onMergeBackward={props.onMergeBackward}
        onSplit={props.onSplit}
        onText={(text) => props.onUpdate({ ...props.block, text })}
        onReplace={props.onReplace}
        onInsertAfter={props.onInsertAfter}
        onOpenNote={props.onOpenNote}
        onOpenIssue={props.onOpenIssue}
        onEditorTelemetry={props.onEditorTelemetry}
      />
    </View>
  );
}

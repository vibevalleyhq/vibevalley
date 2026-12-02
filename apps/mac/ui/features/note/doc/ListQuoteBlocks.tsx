import { Text, View, type ViewRef } from "nsh";
import { Input } from "nsh/base";

import { t } from "@vibevalley/i18n";
import type { DocBlock, Issue, IssueId, Note, NoteId } from "@vibevalley/protocol";

import { useVdpNode } from "../../../infra/vdpProbe";
import type { BlockEditorTelemetryPatch, FocusRequest } from "./blockEditorShared";
import { SlashInlineField } from "./inlineSlash";

type ListItemBlockData = Extract<DocBlock, { type: "bulleted" | "numbered" }>;
type QuoteBlockData = Extract<DocBlock, { type: "quote" }>;

const BULLETS = ["•", "◦", "▪"] as const;

/** The marker before a list item: a bullet that changes shape with nesting depth, or the item's number. */
export function listMarker(block: DocBlock, ordinal: number, depth: number): string {
  if (block.type === "numbered") return ordinal > 0 ? `${ordinal}.` : "";
  return BULLETS[depth % BULLETS.length] ?? "•";
}

export function ListItemBlockView(props: {
  readonly block: ListItemBlockData;
  /** This item's number among its siblings (`docListOrdinals`); 0 when it has none to show. */
  readonly ordinal: number;
  readonly depth: number;
  readonly notes?: readonly Note[] | undefined;
  readonly issues?: readonly Issue[] | undefined;
  readonly focused: boolean;
  readonly focusRequest?: FocusRequest | undefined;
  readonly onFocus: () => void;
  readonly onFocusAdjacent?: ((dir: "prev" | "next") => void) | undefined;
  readonly onSplit: (beforeMarkdown: string, afterMarkdown: string) => void;
  readonly onMergeBackward?: (() => void) | undefined;
  readonly onUpdate: (next: ListItemBlockData) => void;
  /** Turns the item into another block (a `/` pick on an empty item). */
  readonly onReplace: (next: DocBlock) => void;
  readonly onInsertAfter: (newBlock: DocBlock) => void;
  readonly onOpenNote?: ((id: NoteId) => void) | undefined;
  readonly onOpenIssue?: ((id: IssueId) => void) | undefined;
  readonly onEditorTelemetry?: ((patch: BlockEditorTelemetryPatch) => void) | undefined;
}) {
  const ordered = () => props.block.type === "numbered";
  const marker = () => listMarker(props.block, props.ordinal, props.depth);
  let itemRef: ViewRef | undefined;
  useVdpNode({ testId: `doc-list-item-${props.block.id}`, role: "listitem", text: marker, getRef: () => itemRef });
  return (
    <View
      ref={(el) => {
        itemRef = el;
      }}
      testID={`doc-list-item-${props.block.id}`}
      class="min-w-0 flex-row items-start gap-2"
    >
      {/* Same 16px marker slot as a todo's checkbox: a bullet sits on its center, numbers end at its right edge. */}
      <View class={`h-6 w-4 shrink-0 flex-row items-center ${ordered() ? "justify-end" : "justify-center"}`}>
        <Text testID={`doc-list-marker-${props.block.id}`} class="tabular-nums text-xs leading-5 text-muted">
          {marker()}
        </Text>
      </View>
      <SlashInlineField
        blockId={props.block.id}
        value={props.block.text}
        placeholder={t("web.note.doc.listItemPlaceholder")}
        notes={props.notes}
        issues={props.issues}
        focused={props.focused}
        focusRequest={props.focusRequest}
        contentClass="px-0 py-0.5"
        textClass="text-sm leading-5 text-ink"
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

export function QuoteBlockView(props: {
  readonly block: QuoteBlockData;
  readonly notes: readonly Note[];
  readonly issues: readonly Issue[];
  readonly focused: boolean;
  readonly focusRequest?: FocusRequest | undefined;
  readonly onFocus: () => void;
  readonly onFocusAdjacent?: ((dir: "prev" | "next") => void) | undefined;
  readonly onMergeBackward?: (() => void) | undefined;
  readonly onUpdate: (next: QuoteBlockData) => void;
  /** Turns the quote into another block (a `/` pick on an empty quote). */
  readonly onReplace: (next: DocBlock) => void;
  readonly onInsertAfter: (newBlock: DocBlock) => void;
  readonly onOpenNote: (id: NoteId) => void;
  readonly onOpenIssue: (id: IssueId) => void;
  readonly onEditorTelemetry?: ((patch: BlockEditorTelemetryPatch) => void) | undefined;
}) {
  return (
    <View testID={`doc-quote-${props.block.id}`} class="min-w-0 flex-row gap-2.5 py-1">
      <View class="w-0.5 shrink-0 self-stretch rounded-full bg-accent" />
      <SlashInlineField
        blockId={props.block.id}
        wrapperClass="relative min-w-0 flex-1 gap-1"
        inputTestID={`doc-quote-text-${props.block.id}`}
        value={props.block.text}
        placeholder={t("web.note.doc.quotePlaceholder")}
        notes={props.notes}
        issues={props.issues}
        focused={props.focused}
        sendFocusedToField={false}
        focusRequest={props.focusRequest}
        textClass="text-sm italic leading-6 text-muted"
        onFocus={props.onFocus}
        onFocusAdjacent={props.onFocusAdjacent}
        onMergeBackward={props.onMergeBackward}
        onText={(text) => props.onUpdate({ ...props.block, text })}
        onReplace={props.onReplace}
        onInsertAfter={props.onInsertAfter}
        onOpenNote={props.onOpenNote}
        onOpenIssue={props.onOpenIssue}
        onEditorTelemetry={props.onEditorTelemetry}
      >
        <If when={props.block.attribution !== undefined}>
          <Input
            testID={`doc-quote-attr-${props.block.id}`}
            value={props.block.attribution ?? ""}
            placeholder={t("web.note.doc.attributionPlaceholder")}
            multiline
            scrollbar={false}
            submitBehavior="submit"
            onFocus={props.onFocus}
            onChange={(e) => props.onUpdate({ ...props.block, attribution: e.value || undefined })}
            class="min-w-0 w-full bg-transparent px-1 py-0 text-xs text-muted placeholder:text-faint"
          />
        </If>
      </SlashInlineField>
    </View>
  );
}

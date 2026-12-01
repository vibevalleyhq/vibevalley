import { computed, signal, Text, untracked, View } from "nsh";

import { t } from "@vibevalley/i18n";
import type { DocBlock, EmbedDisplayMode, Issue, IssueId, Note, NoteId } from "@vibevalley/protocol";

import { Button } from "../../../design/Button";
import { Icon } from "../../../design/Icon";
import { Pressable } from "../../../design/layout";
import { api } from "../../../infra/api";
import { reportIgnored } from "../../../infra/uiLogger";
import type { BlockEditorTelemetryPatch, FocusRequest } from "./blockEditorShared";
import { detectWikilinkTrigger, formatWikilinkToken, makeBlockId, matchMarkdownInputRule, stripSlashTrigger } from "./docOps";
import { useInlineSlash } from "./inlineSlash";
import { RichInlineField, type RichInlineCaretContext } from "./RichInlineField";
import { WikilinkMenu, type WikilinkSuggestion } from "./WikilinkMenu";

type ProseBlockData = Extract<DocBlock, { type: "prose" }>;

export function ProseBlockView(props: {
  readonly block: ProseBlockData;
  readonly notes: readonly Note[];
  readonly issues: readonly Issue[];
  readonly focused: boolean;
  readonly focusRequest?: FocusRequest | undefined;
  readonly onFocus: () => void;
  readonly onFocusAdjacent?: ((dir: "prev" | "next") => void) | undefined;
  readonly onSplit?: ((selStart: number, selEnd: number) => void) | undefined;
  readonly onMergeBackward?: (() => void) | undefined;
  readonly onUpdate: (next: DocBlock) => void;
  readonly onInsertAfter: (newBlock: DocBlock) => void;
  readonly onDelete: () => void;
  readonly onOpenNote: (id: NoteId) => void;
  readonly onOpenIssue: (id: IssueId) => void;
  readonly onRequestAiImage?: ((afterBlockId: string) => void) | undefined;
  readonly onEditorTelemetry?: ((patch: BlockEditorTelemetryPatch) => void) | undefined;
}) {
  // The link menu's trigger reads the slash state, so it is wired in once it exists; before that no menu is open.
  let linkMenuOpen = () => false;
  const slash = useInlineSlash({
    blockId: () => props.block.id,
    text: () => props.block.text,
    focused: () => props.focused,
    onText: (cleaned) => props.onUpdate({ ...props.block, text: cleaned }),
    onReplace: (next) => props.onUpdate(next),
    onInsertAfter: (next) => props.onInsertAfter(next),
    alsoOpen: () => linkMenuOpen(),
    onRequestAiImage: () => {
      if (props.onRequestAiImage === undefined) return false;
      props.onRequestAiImage(props.block.id);
      return true;
    },
  });
  const caretCtx = slash.caret;
  const dismissedUrlPrompt = signal<string | undefined>(undefined);

  const standaloneUrl = computed(() => {
    const trimmed = props.block.text.trim();
    if (!/^https?:\/\/\S+$/iu.test(trimmed)) return undefined;
    return trimmed;
  });

  const showUrlConvertStrip = computed(() => {
    const url = standaloneUrl();
    if (!url) return false;
    if (!slash.editing()) return false;
    return dismissedUrlPrompt() !== url;
  });

  const convertUrlToEmbed = (mode: EmbedDisplayMode) => {
    const url = standaloneUrl();
    if (!url) return;
    props.onUpdate({ id: props.block.id, type: "embed", url, mode });
    void api.note.embed
      .unfurl({ url })
      .then((meta) => {
        props.onUpdate({ id: props.block.id, type: "embed", url, mode, meta });
      })
      .catch((err) => reportIgnored("proseBlock.op", err));
  };

  const wikiTrigger = computed(() => {
    if (!slash.editing()) return undefined;
    const ctx = caretCtx();
    const hit = detectWikilinkTrigger(ctx.plainBeforeCaret, ctx.plainBeforeCaret.length);
    if (!hit || slash.dismissed(ctx)) return undefined;
    return hit;
  });

  linkMenuOpen = () => wikiTrigger() !== undefined;
  const popupOpen = slash.popupOpen;

  const handleInput = (val: string, ctx: RichInlineCaretContext) => {
    slash.noteInput(ctx);
    const rule = matchMarkdownInputRule(val, props.block.id, false);
    if (rule) {
      props.onUpdate(rule.block);
      return;
    }
    props.onUpdate({ ...props.block, text: val });
  };

  const handleWikilinkSelect = (item: WikilinkSuggestion) => {
    const trig = untracked(wikiTrigger);
    if (!trig) return;
    const ctx = untracked(caretCtx);
    const pmFrom = ctx.pmPositions[trig.startIndex] ?? ctx.pmTo;

    if (trig.mode === "embed") {
      const fieldRef = slash.fieldRef();
      const cleaned = fieldRef
        ? fieldRef.deleteRangeAndSync(pmFrom, ctx.pmTo)
        : stripSlashTrigger(ctx.plainBeforeCaret, trig.startIndex, ctx.plainBeforeCaret.length);
      const embedBlock: DocBlock =
        item.kind === "note"
          ? { id: cleaned === "" ? props.block.id : makeBlockId(), type: "baseEmbed", noteId: item.note.id }
          : { id: cleaned === "" ? props.block.id : makeBlockId(), type: "issueCard", issueId: item.issue.id };
      if (cleaned === "") {
        props.onUpdate(embedBlock);
      } else {
        props.onUpdate({ ...props.block, text: cleaned });
        props.onInsertAfter(embedBlock);
      }
      return;
    }

    const fieldRef = slash.fieldRef();
    if (fieldRef) {
      if (trig.mode === "issue" && item.kind === "issue") {
        fieldRef.replaceRangeWithVvRef(pmFrom, ctx.pmTo, {
          kind: "issueNumber",
          id: String(item.issue.number),
          label: `#${item.issue.number}`,
          raw: `#${item.issue.number}`,
        });
      } else if (item.kind === "note") {
        fieldRef.replaceRangeWithVvRef(pmFrom, ctx.pmTo, {
          kind: "note",
          id: item.note.id,
          label: item.note.title,
          raw: formatWikilinkToken("note", item.note.id, item.note.title),
        });
      } else {
        const label = `#${item.issue.number} ${item.issue.title}`;
        fieldRef.replaceRangeWithVvRef(pmFrom, ctx.pmTo, {
          kind: "issue",
          id: item.issue.id,
          label,
          raw: formatWikilinkToken("issue", item.issue.id, label),
        });
      }
    }
  };

  return (
    <View ref={slash.anchorRef} testID={`doc-prose-${props.block.id}`} class="relative min-w-0">
      <Pressable
        role="region"
        testID={`doc-prose-rich-${props.block.id}`}
        text={() => props.block.text}
        onPress={() => {
          props.onFocus();
          slash.fieldRef()?.focus("end");
        }}
        class="min-w-0"
      >
        <RichInlineField
          ref={slash.field.ref}
          testID={`doc-block-input-${props.block.id}`}
          blockId={props.block.id}
          accessibilityLabel={props.block.text || t("web.note.blocks.start")}
          value={props.block.text}
          placeholder={t("web.note.blocks.start")}
          notes={props.notes}
          issues={props.issues}
          focused={props.focused}
          focusRequest={props.focusRequest}
          popupOpen={popupOpen()}
          turnIntoBlock={props.block}
          onTurnInto={props.onUpdate}
          textClass="w-full min-w-0 text-base leading-7 text-ink"
          lineHeightPx={28}
          onFocus={() => {
            slash.focus(true);
            props.onFocus();
          }}
          onBlur={() => slash.focus(false)}
          onSelectionChange={slash.field.onSelectionChange}
          onUpdate={handleInput}
          onSplit={(beforeMd, afterMd) => {
            if (untracked(popupOpen)) return;
            const rule = matchMarkdownInputRule(beforeMd, props.block.id, true);
            if (rule) {
              props.onUpdate(rule.block);
              return;
            }
            if (afterMd === "" && props.onSplit) {
              props.onUpdate({ ...props.block, text: beforeMd });
              props.onInsertAfter({ id: makeBlockId(), type: "prose", text: "" });
              return;
            }
            props.onUpdate({ ...props.block, text: beforeMd });
            props.onInsertAfter({ id: makeBlockId(), type: "prose", text: afterMd });
          }}
          onMergeBackward={() => {
            if (props.onMergeBackward) props.onMergeBackward();
            else if (props.block.text === "") props.onDelete();
          }}
          onFocusAdjacent={props.onFocusAdjacent}
          onCapturedPopupKey={slash.field.onCapturedPopupKey}
          onOpenNote={props.onOpenNote}
          onOpenIssue={props.onOpenIssue}
          onEditorTelemetry={props.onEditorTelemetry}
        />
      </Pressable>

      <If when={showUrlConvertStrip()}>
        <View
          testID={`doc-prose-embed-strip-${props.block.id}`}
          class="mt-1 flex-row flex-wrap items-center justify-between gap-2 rounded-md border border-line bg-side px-2.5 py-1.5"
        >
          <View class="min-w-0 flex-row items-center gap-1.5">
            <Icon name="link" size={12} tone="accent" />
            <Text class="text-2xs text-muted">{t("web.note.embed.pasteHint")}</Text>
          </View>
          <View class="flex-row items-center gap-1">
            <Button size="compact" tone="quiet" testID={`doc-prose-embed-keep-${props.block.id}`} onPress={() => dismissedUrlPrompt.set(standaloneUrl())}>
              {t("web.note.embed.keepLink")}
            </Button>
            <Button size="compact" tone="quiet" testID={`doc-prose-embed-card-${props.block.id}`} onPress={() => convertUrlToEmbed("card")}>
              {t("web.note.embed.upgradeCard")}
            </Button>
            <Button size="compact" tone="primary" testID={`doc-prose-embed-player-${props.block.id}`} onPress={() => convertUrlToEmbed("player")}>
              {t("web.note.embed.upgradePlayer")}
            </Button>
          </View>
        </View>
      </If>

      {slash.menu(`doc-slash-menu-${props.block.id}`)}
      <WikilinkMenu
        open={slash.trigger() === undefined && wikiTrigger() !== undefined}
        mode={wikiTrigger()?.mode ?? "wikilink"}
        query={wikiTrigger()?.query ?? ""}
        placement={slash.placement()}
        notes={props.notes}
        issues={props.issues}
        testID={`doc-wikilink-menu-${props.block.id}`}
        onSelect={handleWikilinkSelect}
        onClose={slash.dismiss}
      />
    </View>
  );
}

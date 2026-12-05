import { Clipboard, computed, effect, signal, Text, View, type JSX } from "nsh";
import { Editor, Input, MenuItem, type EditorRef } from "nsh/base";

import { t } from "@vibevalley/i18n";
import { CalloutToneValues, type DocBlock, type Issue, type IssueId, type Note, type NoteId } from "@vibevalley/protocol";

import { Button } from "../../../design/Button";
import { TextInput } from "../../../design/Field";
import { useDesignHost } from "../../../design/host";
import { Icon } from "../../../design/Icon";
import { IconButton } from "../../../design/IconButton";
import { Menu } from "../../../design/Menu";
import { motionClass, popupTransition } from "../../../design/motion";
import { Popover } from "../../../design/Popover";
import { Bubble } from "../../../design/Tip";
import { toast } from "../../../design/toasts";
import { mix } from "../../../design/tone";
import { useTimeout } from "../../../infra/base/timer";
import type { FocusRequest } from "./blockEditorShared";
import { calloutToneLabel, calloutVisualOf, extractTocEntries } from "./docOps";
import { useInlineSlash } from "./inlineSlash";
import { LinkCard } from "./LinkCard";
import { RichInlineField } from "./RichInlineField";

type ToggleBlockData = Extract<DocBlock, { type: "toggle" }>;
type CalloutBlockData = Extract<DocBlock, { type: "callout" }>;
type CodeBlockData = Extract<DocBlock, { type: "code" }>;
type BookmarkBlockData = Extract<DocBlock, { type: "bookmark" }>;
type TocBlockData = Extract<DocBlock, { type: "toc" }>;
type PageBreakBlockData = Extract<DocBlock, { type: "pageBreak" }>;

const menuPopupClass = `min-w-44 gap-0.5 rounded-lg border border-line-strong bg-elevated p-1 shadow-float ${motionClass("transition-opacity duration-120 ease-out")}`;
import { menuRowClass } from "../../../design/MenuRow";
import { reportIgnored } from "../../../infra/uiLogger";

export function ToggleBlockView(props: {
  readonly block: ToggleBlockData;
  readonly notes: readonly Note[];
  readonly issues: readonly Issue[];
  readonly focusRequest?: FocusRequest | undefined;
  readonly onFocus?: (() => void) | undefined;
  readonly onUpdate: (next: ToggleBlockData) => void;
  /** Opens the toggle and puts an empty paragraph first in its body. */
  readonly onAddChild: () => void;
  readonly onOpenNote: (id: NoteId) => void;
  readonly onOpenIssue: (id: IssueId) => void;
  readonly renderChildren: (children: () => readonly DocBlock[]) => JSX.Element;
}) {
  const isCollapsed = () => props.block.collapsed === true;
  const children = () => props.block.children ?? [];

  return (
    <View testID={`doc-toggle-${props.block.id}`} class="min-w-0 py-1">
      {/* The 16px button and 8px gap put the title on the same 24px edge as list text. */}
      <View class="min-w-0 flex-row items-start gap-2">
        <View
          role="button"
          testID={`doc-toggle-btn-${props.block.id}`}
          accessibilityLabel={props.block.title || t("web.note.doc.slash.toggle.label")}
          tooltip={<Bubble text={props.block.title || t("web.note.doc.slash.toggle.label")} />}
          accessibilityState={{ expanded: !isCollapsed() }}
          onPress={() => props.onUpdate({ ...props.block, collapsed: !isCollapsed() })}
          class="h-6 w-4 shrink-0 items-center justify-center rounded-xs hover:bg-hover"
        >
          <Icon name={isCollapsed() ? "next" : "choose"} size={12} tone="muted" />
        </View>
        <RichInlineField
          testID={`doc-toggle-title-${props.block.id}`}
          blockId={props.block.id}
          value={props.block.title}
          placeholder={t("web.note.doc.toggleTitlePlaceholder")}
          notes={props.notes}
          issues={props.issues}
          enterBehavior="submit"
          onSubmit={props.onAddChild}
          lineHeightPx={20}
          contentClass="px-0 py-0.5"
          class="min-w-0 flex-1"
          textClass="w-full min-w-0 text-sm font-semibold leading-5 text-ink"
          focusRequest={props.focusRequest}
          onFocus={props.onFocus}
          onUpdate={(nextTitle) => props.onUpdate({ ...props.block, title: nextTitle })}
          onOpenNote={props.onOpenNote}
          onOpenIssue={props.onOpenIssue}
        />
      </View>
      {/* Children start on the title's edge: 8px + 1px rule + 15px = the indent token's 24px. */}
      <If when={!isCollapsed()}>
        <View testID={`doc-toggle-body-${props.block.id}`} class="mt-1 ml-2 min-w-0 gap-0 border-l border-line pl-[15px]">
          <If
            when={children().length > 0}
            else={
              <View role="button" testID={`doc-toggle-empty-${props.block.id}`} onPress={props.onAddChild} class="min-w-0 py-0.5">
                <Text class="text-sm leading-5 text-faint">{t("web.note.doc.toggleBodyPlaceholder")}</Text>
              </View>
            }
          >
            {props.renderChildren(children)}
          </If>
        </View>
      </If>
    </View>
  );
}

export function CalloutBlockView(props: {
  readonly block: CalloutBlockData;
  readonly notes: readonly Note[];
  readonly issues: readonly Issue[];
  readonly focused: boolean;
  readonly focusRequest?: FocusRequest | undefined;
  readonly onFocus?: (() => void) | undefined;
  readonly onUpdate: (next: CalloutBlockData) => void;
  readonly onInsertAfter: (newBlock: DocBlock) => void;
  readonly onOpenNote: (id: NoteId) => void;
  readonly onOpenIssue: (id: IssueId) => void;
}) {
  // A pick never replaces the callout (its tone and title would go): the chosen block lands below it.
  const slash = useInlineSlash({
    blockId: () => props.block.id,
    text: () => props.block.text,
    focused: () => props.focused,
    onText: (text) => props.onUpdate({ ...props.block, text }),
    onInsertAfter: (next) => props.onInsertAfter(next),
  });
  const toneOpen = signal(false);
  const visual = () => calloutVisualOf(props.block.tone);
  const tint = () => visual().tint;

  // A 3px rule and a faint ground; no border, so stacked callouts read as notes in the text, not a column of cards.
  return (
    <View
      testID={`doc-callout-${props.block.id}`}
      class="min-w-0 flex-row overflow-hidden rounded-sm"
      style={{ backgroundColor: tint() !== undefined ? mix(tint()?.token ?? "ink", tint()?.part ?? 0) : "transparent" }}
    >
      <View class={`w-[3px] shrink-0 self-stretch ${visual().barClass}`} />
      {/* 3px rule + 9px = the 12px inner edge every framed block's text starts on. */}
      <View class="min-w-0 flex-1 gap-0.5 py-2 pr-3 pl-[9px]">
        <View class="min-w-0 flex-row items-start gap-1">
          <Popover
            open={toneOpen()}
            onOpenChange={(e) => toneOpen.set(e.open)}
            placement="bottom"
            align="start"
            offset={4}
            popupClass="flex-row items-center gap-1 rounded-lg border border-line bg-elevated p-1 shadow-float"
            trigger={
              <View
                role="button"
                testID={`doc-callout-tone-trigger-${props.block.id}`}
                accessibilityLabel={visual().label}
                tooltip={<Bubble text={visual().label} />}
                class="-ml-1 size-5 shrink-0 items-center justify-center rounded-xs hover:bg-hover"
              >
                <Icon name={visual().icon} size={14} tone={visual().iconTone} />
              </View>
            }
          >
            <Each of={CalloutToneValues} key={(toneKey) => toneKey}>
              {(toneKey) => {
                const active = () => visual().tone === toneKey();
                return (
                  <View
                    role="button"
                    focusable={false}
                    testID={`doc-callout-tone-${toneKey()}-${props.block.id}`}
                    onPress={() => {
                      props.onUpdate({ ...props.block, tone: toneKey() });
                      toneOpen.set(false);
                    }}
                    class={`rounded-xs px-2 py-1 ${active() ? "bg-selected" : "hover:bg-hover"}`}
                  >
                    <Text class={`text-2xs font-medium ${active() ? "text-ink" : "text-muted"}`}>{calloutToneLabel(toneKey())}</Text>
                  </View>
                );
              }}
            </Each>
          </Popover>
          <RichInlineField
            testID={`doc-callout-title-${props.block.id}`}
            blockId={props.block.id}
            value={props.block.title ?? ""}
            placeholder={visual().label}
            notes={props.notes}
            issues={props.issues}
            enterBehavior="submit"
            lineHeightPx={20}
            class="min-w-0 flex-1"
            contentClass="px-0.5 py-0"
            textClass="w-full min-w-0 text-sm font-semibold leading-5 text-ink"
            onFocus={props.onFocus}
            onUpdate={(nextTitle) => props.onUpdate({ ...props.block, title: nextTitle || undefined })}
            onOpenNote={props.onOpenNote}
            onOpenIssue={props.onOpenIssue}
          />
        </View>
        <View ref={slash.anchorRef} class="relative min-w-0">
          <RichInlineField
            ref={slash.field.ref}
            testID={`doc-callout-text-${props.block.id}`}
            blockId={props.block.id}
            value={props.block.text}
            placeholder={t("web.note.doc.calloutPlaceholder")}
            notes={props.notes}
            issues={props.issues}
            focusRequest={props.focusRequest}
            popupOpen={slash.popupOpen()}
            onFocus={() => {
              slash.focus(true);
              props.onFocus?.();
            }}
            onBlur={() => slash.focus(false)}
            onSelectionChange={slash.field.onSelectionChange}
            onCapturedPopupKey={slash.field.onCapturedPopupKey}
            onUpdate={(nextText, ctx) => {
              slash.noteInput(ctx);
              props.onUpdate({ ...props.block, text: nextText });
            }}
            onOpenNote={props.onOpenNote}
            onOpenIssue={props.onOpenIssue}
          />
          {slash.menu(`doc-slash-menu-${props.block.id}`)}
        </View>
      </View>
    </View>
  );
}

const CODE_LANGUAGES = ["typescript", "rust", "python", "json", "sql", "bash", "markdown", "plaintext"] as const;

export function CodeBlockView(props: {
  readonly block: CodeBlockData;
  readonly focusRequest?: FocusRequest | undefined;
  readonly onFocus?: (() => void) | undefined;
  readonly onUpdate: (next: CodeBlockData) => void;
}) {
  const copied = signal(false);
  const codeFocused = signal(false);
  const copyTimer = useTimeout();
  let editorRef: EditorRef | undefined;
  let lastFocusSeq = -1;

  effect(() => {
    const req = props.focusRequest;
    if (req && req.blockId === props.block.id && req.seq !== lastFocusSeq) {
      lastFocusSeq = req.seq;
      queueMicrotask(() => editorRef?.focus());
    }
  });

  const copyCode = () => {
    void Clipboard.write({ text: props.block.code })
      .then(() => {
        copied.set(true);
        toast(t("web.base.rich.copied"));
        copyTimer(() => copied.set(false), 1400);
      })
      .catch((err) => reportIgnored("structuredBlock.op", err));
  };

  return (
    <View testID={`doc-code-${props.block.id}`} class="group relative overflow-hidden rounded-lg border border-line bg-code-bg px-3 py-2.5">
      <Editor
        ref={(el) => {
          editorRef = el;
        }}
        testID={`doc-code-input-${props.block.id}`}
        value={props.block.code}
        language={props.block.language || "plaintext"}
        minRows={2}
        maxRows={18}
        lineNumbers={false}
        folding={false}
        scrollBeyondLastLine={false}
        softWrap
        activeLine={codeFocused()}
        // The default active-line fill is a gray close to code-bg and swallows syntax colors; a faint accent tint keeps them legible in both themes.
        styles={{ activeLine: { backgroundColor: mix("accent", 0.07) } }}
        indentGuides={codeFocused()}
        onFocus={() => {
          codeFocused.set(true);
          props.onFocus?.();
        }}
        onBlur={() => codeFocused.set(false)}
        onChange={(e) => props.onUpdate({ ...props.block, code: e.value })}
        class="w-full"
      />
      <View class="absolute top-1.5 right-1.5 z-10 flex-row items-center gap-1 rounded-md border border-line bg-page px-1.5 py-0.5 opacity-0 shadow-float group-hover:opacity-100 focus-within:opacity-100">
        <Menu
          placement="bottom"
          align="end"
          offset={4}
          popupClass={menuPopupClass}
          popupStartingClass={popupTransition("opacity-0")}
          popupEndingClass={popupTransition("opacity-0")}
          trigger={
            <View role="button" testID={`doc-code-lang-${props.block.id}`} class="rounded-xs px-1.5 py-0.5 hover:bg-hover">
              <Text class="font-mono text-2xs text-muted">{props.block.language || "plaintext"}</Text>
            </View>
          }
        >
          <Each of={CODE_LANGUAGES} key={(lang) => lang}>
            {(lang) => (
              <MenuItem onSelect={() => props.onUpdate({ ...props.block, language: lang() })} class={menuRowClass}>
                <Text class="min-w-0 flex-1 font-mono text-xs text-ink">{lang()}</Text>
                <If when={(props.block.language || "plaintext") === lang()}>
                  <Icon name="check" size={12} tone="accent" />
                </If>
              </MenuItem>
            )}
          </Each>
        </Menu>
        <IconButton
          icon={copied() ? "check" : "copy"}
          size={12}
          label={t("web.base.rich.copy")}
          onClick={copyCode}
          testid={`doc-code-copy-${props.block.id}`}
        />
      </View>
    </View>
  );
}

export { TableBlockView } from "./TableBlockView";

function domainOf(rawUrl: string): string {
  const m = /^https?:\/\/([^/?#]+)/iu.exec(rawUrl.trim());
  return m?.[1] ?? rawUrl;
}

export function BookmarkBlockView(props: { readonly block: BookmarkBlockData; readonly onUpdate: (next: DocBlock) => void }) {
  const host = useDesignHost();
  const inspectorOpen = signal(false);

  const upgradeToEmbed = () => {
    const raw = props.block.url.trim();
    if (!raw) return;
    props.onUpdate({
      id: props.block.id,
      type: "embed",
      url: raw,
      mode: "card",
      ...(props.block.title || props.block.description
        ? {
            meta: {
              provider: "web",
              canonicalUrl: raw,
              ...(props.block.title ? { title: props.block.title } : {}),
              ...(props.block.description ? { description: props.block.description } : {}),
              siteName: domainOf(raw),
            },
          }
        : {}),
    });
  };

  return (
    <LinkCard
      testID={`doc-bookmark-${props.block.id}`}
      pressTestID={`doc-bookmark-open-${props.block.id}`}
      title={props.block.title || props.block.url || t("web.note.doc.bookmarkEdit")}
      domain={props.block.url.trim() ? domainOf(props.block.url) : undefined}
      description={props.block.description}
      onOpen={() => {
        if (props.block.url.trim()) {
          void host.openExternal(props.block.url);
        } else {
          inspectorOpen.set(true);
        }
      }}
      actions={
        <>
          <If when={props.block.url.trim().length > 0}>
            <Button size="compact" tone="quiet" testID={`doc-bookmark-upgrade-${props.block.id}`} onPress={upgradeToEmbed}>
              {t("web.note.embed.upgradeCard")}
            </Button>
            <IconButton
              icon="open"
              size={12}
              label={t("web.note.doc.bookmarkOpen")}
              onClick={() => void host.openExternal(props.block.url)}
              testid={`doc-bookmark-ext-${props.block.id}`}
            />
          </If>
          <Popover
            open={inspectorOpen()}
            onOpenChange={(e) => inspectorOpen.set(e.open)}
            placement="bottom"
            align="end"
            offset={6}
            popupClass="w-80 gap-2 rounded-lg border border-line bg-elevated p-3 shadow-float"
            trigger={
              <View
                role="button"
                testID={`doc-bookmark-edit-${props.block.id}`}
                accessibilityLabel={t("web.note.doc.bookmarkEdit")}
                tooltip={<Bubble text={t("web.note.doc.bookmarkEdit")} />}
                class="rounded-xs p-1 hover:bg-hover"
              >
                <Icon name="edit" size={13} tone="muted" />
              </View>
            }
          >
            <TextInput
              testID={`doc-bookmark-url-${props.block.id}`}
              value={props.block.url}
              placeholder="https://..."
              onInput={(v) => props.onUpdate({ ...props.block, url: v })}
            />
            <TextInput
              testID={`doc-bookmark-title-${props.block.id}`}
              value={props.block.title ?? ""}
              placeholder={t("web.note.doc.titleOptional")}
              onInput={(v) => props.onUpdate({ ...props.block, title: v || undefined })}
            />
            <TextInput
              testID={`doc-bookmark-desc-${props.block.id}`}
              value={props.block.description ?? ""}
              placeholder={t("web.note.doc.descOptional")}
              onInput={(v) => props.onUpdate({ ...props.block, description: v || undefined })}
            />
          </Popover>
        </>
      }
    />
  );
}

export function TocBlockView(props: {
  readonly block: TocBlockData;
  readonly allBlocks: readonly DocBlock[];
  readonly onUpdate: (next: TocBlockData) => void;
  readonly onScrollToBlock?: ((blockId: string) => void) | undefined;
  readonly outlineShown?: boolean | undefined;
}) {
  const maxLevel = () => props.block.maxLevel ?? 3;
  const entries = computed(() => extractTocEntries(props.allBlocks, maxLevel()));
  // Beside the outline rail the same headings would show twice; folded until asked for.
  const opened = signal(false);
  const folded = () => props.outlineShown === true && !opened();

  return (
    <View testID={`doc-toc-${props.block.id}`} class="group relative min-w-0 gap-1.5 border-l-2 border-line py-1 pl-3">
      <View class="relative min-h-6 flex-row items-center pr-24">
        <View
          role="button"
          testID={`doc-toc-fold-${props.block.id}`}
          accessibilityState={{ expanded: !folded() }}
          onPress={() => opened.set(folded())}
          class="flex-row items-center gap-1 rounded-xs px-0.5 hover:bg-hover"
        >
          <If when={props.outlineShown === true}>
            <Icon name={folded() ? "expand" : "choose"} size={10} tone="faint" />
          </If>
          <Text class="text-2xs font-semibold text-faint">{t("web.note.doc.tocTitle")}</Text>
        </View>
        <View class="absolute top-0 right-0 flex-row items-center gap-1 opacity-0 group-hover:opacity-100 focus-within:opacity-100">
          <Each of={[1, 2, 3] as const} key={(lvl) => String(lvl)}>
            {(lvl) => (
              <View
                role="button"
                testID={`doc-toc-level-${lvl()}-${props.block.id}`}
                onPress={() => props.onUpdate({ ...props.block, maxLevel: lvl() })}
                class={`rounded-xs px-1.5 py-0.5 ${maxLevel() === lvl() ? "bg-selected" : "hover:bg-hover"}`}
              >
                <Text class={`font-mono text-2xs ${maxLevel() === lvl() ? "font-semibold text-ink" : "text-faint"}`}>{`H${lvl()}`}</Text>
              </View>
            )}
          </Each>
        </View>
      </View>
      <If when={!folded()}>
        <If when={entries().length > 0} else={<Text class="text-xs text-faint">{t("web.note.doc.tocEmpty")}</Text>}>
          <View class="gap-0.5">
            <Each of={entries()} key={(entry) => entry.blockId}>
              {(entry) => (
                <View
                  role="button"
                  testID={`doc-toc-entry-${entry().blockId}`}
                  onPress={() => props.onScrollToBlock?.(entry().blockId)}
                  class="rounded-sm py-0.5 pr-2 hover:bg-hover"
                  style={{ paddingLeft: 4 + Math.max(0, entry().level - 1) * 14 }}
                >
                  <Text class={`truncate text-xs ${entry().level === 1 ? "font-medium text-ink" : "text-muted"}`}>{entry().text}</Text>
                </View>
              )}
            </Each>
          </View>
        </If>
      </If>
    </View>
  );
}

export { MathBlockView } from "./MathBlockView";

export { ColumnsBlockView } from "./ColumnsBlockView";

export function PageBreakBlockView(props: {
  readonly block: PageBreakBlockData;
  readonly slideIndex: number;
  readonly onUpdate: (next: PageBreakBlockData) => void;
}) {
  return (
    <View testID={`doc-page-break-${props.block.id}`} class="my-2 min-w-0 gap-1.5 border-t border-dashed border-line-strong pt-3">
      <View class="min-w-0 flex-row items-start gap-2">
        <View class="mt-0.5 shrink-0 rounded-sm bg-side px-1.5 py-0.5">
          <Text class="text-2xs font-semibold text-accent">{t("web.note.doc.slideLabel", { n: props.slideIndex })}</Text>
        </View>
        <Input
          testID={`doc-page-break-title-${props.block.id}`}
          value={props.block.title ?? ""}
          placeholder={t("web.note.doc.slideTitlePlaceholder")}
          multiline
          scrollbar={false}
          submitBehavior="submit"
          onChange={(e) => props.onUpdate({ ...props.block, title: e.value || undefined })}
          class="min-w-0 flex-1 bg-transparent px-1 py-0 text-xs font-medium text-ink placeholder:text-faint"
        />
      </View>
      <If when={props.block.speakerNotes !== undefined}>
        <Input
          testID={`doc-page-break-notes-${props.block.id}`}
          value={props.block.speakerNotes ?? ""}
          placeholder={t("web.note.doc.speakerNotesPlaceholder")}
          multiline
          scrollbar={false}
          submitBehavior="submit"
          onChange={(e) => props.onUpdate({ ...props.block, speakerNotes: e.value || undefined })}
          class="min-w-0 w-full bg-transparent px-1 py-0.5 text-xs text-muted placeholder:text-faint"
        />
      </If>
    </View>
  );
}

import { cleanup, computed, keymap, Scroll, signal, Text, untracked, View } from "nsh";

import { t } from "@vibevalley/i18n";
import type { DocBlock, DocView, Issue, IssueId, Note, NoteId } from "@vibevalley/protocol";

import { Icon } from "../../design/Icon";
import { IconButton } from "../../design/IconButton";
import { Empty, Kbd } from "../../design/layout";
import { mix } from "../../design/tone";
import { reasonOf } from "../../infra/api";
import { useNow } from "../../infra/base/dom";
import { useBoardSlice } from "../../infra/frame";
import { ready, useQuery } from "../../infra/query";
import { docListOrdinals } from "../../infra/rich";
import { useRouter } from "../../infra/router";
import { useVdpNode } from "../../infra/vdpProbe";
import { calloutVisualOf } from "./doc/docOps";
import { DollyMotionBlockView } from "./doc/DollyMotionBlockView";
import { InlineRichText } from "./doc/InlineRichText";
import { listMarker } from "./doc/ListQuoteBlocks";
import { RichEmbedBlockView } from "./doc/RichEmbedBlockView";
import { SvgArtifactBlockView } from "./doc/SvgArtifactBlockView";
import { noteHref, useNote, useNotes } from "./NoteCard";
import { elapsedText, presenterOf, stepped } from "./slides";
import { noteDocQuery } from "./store";

interface SlideItem {
  readonly id: string;
  readonly title: string;
  readonly subtitle: string;
  readonly notes: string;
  readonly blocks: readonly DocBlock[];
}

function summarizeBlock(block: DocBlock): string {
  switch (block.type) {
    case "heading":
    case "prose":
    case "bulleted":
    case "numbered":
    case "todo":
    case "quote":
      return block.text;
    case "callout":
      return [block.title, block.text].filter(Boolean).join(" — ");
    case "toggle":
      return block.title;
    case "code":
      return block.language ? `[${block.language}]` : "[code]";
    case "table":
      return block.headers.join(" | ");
    case "bookmark":
      return block.title ?? block.url;
    case "diagram":
      return block.title ?? "Diagram";
    case "chart":
      return block.title ?? "Chart";
    case "math":
      return block.expression;
    case "svgArtifact":
      return block.title ?? "Interactive SVG";
    case "embed":
      return block.meta?.title ?? block.url;
    case "motionScene":
      return block.title ?? "Dolly 2D Motion";
    case "widget":
      return block.title ?? block.widgetId;
    case "kpi":
      return block.items.map((k) => `${k.label}: ${k.value}`).join(" · ");
    case "pageBreak":
      return block.title ?? "";
    case "divider":
    case "toc":
    case "columns":
    case "column":
    case "compare":
    case "media":
    case "preview":
    case "baseEmbed":
    case "issueCard":
    case "issueList":
      return "";
  }
}

interface PresenterBlockContext {
  readonly notes: readonly Note[];
  readonly issues: readonly Issue[];
  readonly onOpenNote: (id: NoteId) => void;
  readonly onOpenIssue: (id: IssueId) => void;
}

function columnRatioOf(column: DocBlock): number {
  return column.type === "column" ? (column.widthRatio ?? 1) : 1;
}

function isListItemType(type: DocBlock["type"]): boolean {
  return type === "bulleted" || type === "numbered" || type === "todo";
}

/** Sibling blocks on a slide, numbered by Rust; items of one list kind sit close together. */
function PresenterBlockList(props: PresenterBlockContext & { readonly blocks: readonly DocBlock[]; readonly depth: number }) {
  const ordinals = computed(() => docListOrdinals(props.blocks));
  return (
    <Each of={props.blocks} key={(b) => b.id}>
      {(block, idx) => {
        const prev = () => props.blocks[idx() - 1];
        const joined = () => {
          const p = prev();
          return p !== undefined && isListItemType(block().type) && p.type === block().type;
        };
        return (
          <View class={idx() === 0 ? "" : joined() ? "mt-1" : "mt-3"}>
            <PresenterSlideBlock
              block={block()}
              ordinal={ordinals()[idx()] ?? 0}
              depth={props.depth}
              notes={props.notes}
              issues={props.issues}
              onOpenNote={props.onOpenNote}
              onOpenIssue={props.onOpenIssue}
            />
          </View>
        );
      }}
    </Each>
  );
}

function PresenterSlideBlock(props: {
  readonly block: DocBlock;
  readonly ordinal: number;
  readonly depth: number;
  readonly notes: readonly Note[];
  readonly issues: readonly Issue[];
  readonly onOpenNote: (id: NoteId) => void;
  readonly onOpenIssue: (id: IssueId) => void;
}) {
  const isSpecial = () => {
    const type = props.block.type;
    return (
      type === "callout" ||
      type === "quote" ||
      type === "todo" ||
      type === "toggle" ||
      type === "code" ||
      type === "bulleted" ||
      type === "numbered" ||
      type === "columns" ||
      type === "kpi" ||
      type === "divider" ||
      type === "svgArtifact" ||
      type === "embed" ||
      type === "motionScene"
    );
  };

  return (
    <>
      <If when={props.block.type === "callout" ? props.block : undefined}>
        {(blk) => {
          const visual = () => calloutVisualOf(blk().tone);
          const tint = () => visual().tint;
          return (
            <View
              testID={`presenter-block-callout-${blk().id}`}
              class="flex-row overflow-hidden rounded-sm"
              style={{ backgroundColor: tint() !== undefined ? mix(tint()?.token ?? "ink", (tint()?.part ?? 0) * 1.5) : "transparent" }}
            >
              <View class={`w-[3px] shrink-0 self-stretch ${visual().barClass}`} />
              <View class="min-w-0 flex-1 gap-1 py-3 pr-4 pl-3.5">
                <View class="flex-row items-center gap-2">
                  <Icon name={visual().icon} size={16} tone={visual().iconTone} />
                  <If when={blk().title}>{(title) => <Text class="min-w-0 flex-1 text-lg font-semibold text-ink">{title()}</Text>}</If>
                </View>
                <If when={blk().text.trim() !== ""}>
                  <InlineRichText
                    text={blk().text}
                    textClass="text-lg"
                    containerClass="px-0"
                    notes={props.notes}
                    issues={props.issues}
                    onOpenNote={props.onOpenNote}
                    onOpenIssue={props.onOpenIssue}
                  />
                </If>
              </View>
            </View>
          );
        }}
      </If>

      <If when={props.block.type === "quote" ? props.block : undefined}>
        {(blk) => (
          <View testID={`presenter-block-quote-${blk().id}`} class="flex-row gap-3 py-1">
            <View class="w-1 shrink-0 self-stretch rounded-full bg-accent" />
            <View class="min-w-0 flex-1 gap-1">
              <InlineRichText
                text={blk().text}
                textClass="text-lg italic"
                toneClass="text-muted"
                containerClass="px-0"
                notes={props.notes}
                issues={props.issues}
                onOpenNote={props.onOpenNote}
                onOpenIssue={props.onOpenIssue}
              />
              <If when={blk().attribution}>{(attr) => <Text class="text-sm text-faint">{`— ${attr()}`}</Text>}</If>
            </View>
          </View>
        )}
      </If>

      <If when={props.block.type === "todo" ? props.block : undefined}>
        {(blk) => (
          <View testID={`presenter-block-todo-${blk().id}`} class="flex-row items-start gap-2.5 py-0.5">
            <View
              class={`mt-1.5 size-4 shrink-0 items-center justify-center rounded-xs border ${
                blk().checked ? "border-accent bg-accent" : "border-line-strong bg-page"
              }`}
            >
              <If when={blk().checked}>
                <Icon name="check" size={10} tone="paper" />
              </If>
            </View>
            <View class="min-w-0 flex-1">
              <InlineRichText
                text={blk().text}
                textClass={blk().checked ? "text-lg line-through" : "text-lg"}
                toneClass={blk().checked ? "text-muted" : "text-ink"}
                containerClass="px-0"
                notes={props.notes}
                issues={props.issues}
                onOpenNote={props.onOpenNote}
                onOpenIssue={props.onOpenIssue}
              />
            </View>
          </View>
        )}
      </If>

      <If when={props.block.type === "toggle" ? props.block : undefined}>
        {(blk) => (
          <View testID={`presenter-block-toggle-${blk().id}`} class="gap-1 py-0.5">
            <View class="flex-row items-center gap-1.5">
              <Icon name="choose" size={14} tone="muted" />
              <Text class="min-w-0 flex-1 text-lg font-semibold text-ink">{blk().title}</Text>
            </View>
            <If when={(blk().children ?? []).length > 0 && blk().collapsed !== true}>
              <View class="ml-2 border-l border-line pl-3">
                <PresenterBlockList
                  blocks={blk().children ?? []}
                  depth={props.depth + 1}
                  notes={props.notes}
                  issues={props.issues}
                  onOpenNote={props.onOpenNote}
                  onOpenIssue={props.onOpenIssue}
                />
              </View>
            </If>
          </View>
        )}
      </If>

      <If when={props.block.type === "code" ? props.block : undefined}>
        {(blk) => (
          <View testID={`presenter-block-code-${blk().id}`} class="gap-1.5 overflow-hidden rounded-md border border-line bg-code-bg px-3.5 py-2.5">
            <If when={blk().language}>{(lang) => <Text class="font-mono text-xs text-faint">{lang()}</Text>}</If>
            <Text class="font-mono text-sm leading-relaxed text-code-ink">{blk().code}</Text>
          </View>
        )}
      </If>

      <If when={props.block.type === "bulleted" || props.block.type === "numbered" ? props.block : undefined}>
        {(blk) => (
          <View testID={`presenter-block-list-${blk().id}`} class="flex-row items-start gap-2.5">
            <View class={`h-7 w-5 shrink-0 flex-row items-center ${blk().type === "numbered" ? "justify-end" : "justify-center"}`}>
              <Text class="text-sm text-muted tabular-nums">{listMarker(blk(), props.ordinal, props.depth)}</Text>
            </View>
            <View class="min-w-0 flex-1">
              <InlineRichText
                text={blk().text}
                textClass="text-lg"
                containerClass="px-0"
                notes={props.notes}
                issues={props.issues}
                onOpenNote={props.onOpenNote}
                onOpenIssue={props.onOpenIssue}
              />
            </View>
          </View>
        )}
      </If>

      <If when={props.block.type === "columns" ? props.block : undefined}>
        {(blk) => (
          <View testID={`presenter-block-columns-${blk().id}`} class="flex-row items-start gap-6">
            <Each of={blk().children ?? []} key={(col) => col.id}>
              {(col) => (
                <View class="min-w-0 flex-1" style={{ flexGrow: columnRatioOf(col()) }}>
                  <PresenterBlockList
                    blocks={col().children ?? []}
                    depth={0}
                    notes={props.notes}
                    issues={props.issues}
                    onOpenNote={props.onOpenNote}
                    onOpenIssue={props.onOpenIssue}
                  />
                </View>
              )}
            </Each>
          </View>
        )}
      </If>

      <If when={props.block.type === "kpi" ? props.block : undefined}>
        {(blk) => (
          <View
            testID={`presenter-block-kpi-${blk().id}`}
            class={
              blk().items.length === 2 || blk().items.length === 4
                ? "grid grid-cols-1 gap-2 sm:grid-cols-2"
                : "grid grid-cols-1 gap-2 sm:grid-cols-2 lg:grid-cols-3"
            }
          >
            <Each of={blk().items} key="index">
              {(metric) => (
                <View class="min-w-0 gap-1 overflow-hidden rounded-md border border-line bg-side px-3.5 py-2.5">
                  <Text class="truncate text-xs text-muted">{metric().label}</Text>
                  <View class="max-w-full flex-row flex-wrap items-baseline gap-1.5">
                    <Text class="text-2xl font-semibold text-ink tabular-nums">{metric().value}</Text>
                    <If when={metric().delta}>{(delta) => <Text class="max-w-full truncate text-xs text-accent tabular-nums">{delta()}</Text>}</If>
                  </View>
                </View>
              )}
            </Each>
          </View>
        )}
      </If>

      <If when={props.block.type === "divider"}>
        <View class="my-1 h-px w-full bg-line" />
      </If>

      <If when={props.block.type === "svgArtifact" ? props.block : undefined}>
        {(blk) => (
          <View testID={`presenter-block-svgArtifact-${blk().id}`}>
            <SvgArtifactBlockView block={blk()} onUpdate={() => {}} />
          </View>
        )}
      </If>

      <If when={props.block.type === "embed" ? props.block : undefined}>
        {(blk) => (
          <View testID={`presenter-block-embed-${blk().id}`}>
            <RichEmbedBlockView block={blk()} onUpdate={() => {}} />
          </View>
        )}
      </If>

      <If when={props.block.type === "motionScene" ? props.block : undefined}>
        {(blk) => (
          <View testID={`presenter-block-motionScene-${blk().id}`}>
            <DollyMotionBlockView block={blk()} onUpdate={() => {}} />
          </View>
        )}
      </If>

      <If when={!isSpecial() && summarizeBlock(props.block) !== ""}>
        <InlineRichText
          text={summarizeBlock(props.block)}
          textClass="text-lg"
          containerClass="px-0"
          notes={props.notes}
          issues={props.issues}
          onOpenNote={props.onOpenNote}
          onOpenIssue={props.onOpenIssue}
        />
      </If>

      <If when={props.block.type !== "toggle" && props.block.type !== "columns" && props.block.collapsed !== true && (props.block.children ?? []).length > 0}>
        <View class="mt-1 pl-7">
          <PresenterBlockList
            blocks={props.block.children ?? []}
            depth={props.depth + 1}
            notes={props.notes}
            issues={props.issues}
            onOpenNote={props.onOpenNote}
            onOpenIssue={props.onOpenIssue}
          />
        </View>
      </If>
    </>
  );
}

function buildSlidesFromDoc(doc: DocView | undefined, fallbackTitle: string): readonly SlideItem[] {
  if (!doc || doc.blocks.length === 0) return [];
  const slides: SlideItem[] = [];
  let curTitle = fallbackTitle || doc.title;
  let curNotes = "";
  let curBlocks: DocBlock[] = [];
  let idx = 0;

  const flush = () => {
    if (curBlocks.length === 0 && slides.length > 0 && !curTitle && !curNotes) return;
    idx += 1;
    const heading = curBlocks.find((b) => b.type === "heading");
    const prose = curBlocks.find((b) => b.type === "prose" && b.text.trim() !== "");
    const title = heading && heading.type === "heading" ? heading.text : curTitle || `${doc.title} (${idx})`;
    const subtitle = prose && prose.type === "prose" ? prose.text : "";
    slides.push({
      id: `slide-${idx}`,
      title,
      subtitle,
      notes: curNotes,
      blocks: curBlocks,
    });
  };

  for (const block of doc.blocks) {
    if (block.type === "pageBreak") {
      if (curBlocks.length > 0 || slides.length === 0) {
        flush();
      }
      curTitle = block.title ?? "";
      curNotes = block.speakerNotes ?? "";
      curBlocks = [];
      continue;
    }
    curBlocks.push(block);
  }
  if (curBlocks.length > 0 || curTitle !== "" || curNotes !== "" || slides.length === 0) {
    flush();
  }
  return slides;
}

export function PresenterPage() {
  useVdpNode({ testId: "presenter-page", role: "region" });
  const router = useRouter();
  const asked = () => presenterOf(`?${router.path().split("?")[1] ?? ""}`);
  return (
    <If
      when={asked()}
      else={
        <View class="h-full flex-1 bg-page">
          <Empty icon="presenter">{t("web.note.page.gone")}</Empty>
        </View>
      }
    >
      {(a) => <Presenter id={a().id} version={a().version} />}
    </If>
  );
}

function Presenter(props: { id: string; version: number }) {
  const router = useRouter();
  const board = useBoardSlice();
  const note = useNote(() => props.id);
  const allNotes = useNotes(() => ({}));
  const docQuery = useQuery(() => noteDocQuery(props.id));
  const at = signal(0);

  const notesList = computed(() => ready(allNotes, []));
  const issuesList = computed(() => board()?.issues ?? []);
  const slides = computed((): readonly SlideItem[] => buildSlidesFromDoc(ready(docQuery, undefined), note.data()?.title ?? ""));
  const pages = () => slides().length;
  const current = () => slides()[at()];
  const nextSlide = () => slides()[at() + 1];
  const openNote = (nid: NoteId) => router.navigate(noteHref(nid));
  const openIssue = (iid: IssueId) => router.navigate(`/issues/${encodeURIComponent(iid)}`);
  const statusText = () => {
    const err = docQuery.error();
    if (err) return reasonOf(err);
    return docQuery.status() === "pending" ? t("web.note.timeline.loading") : t("web.note.doc.empty");
  };
  const goBack = () => router.navigate(noteHref(props.id, props.version > 0 ? props.version : undefined));
  const now = useNow(1000);
  const started = signal(untracked(now));
  const step = (n: 1 | -1) => {
    if (pages() > 0) at.set(stepped({ at: at(), step: n, pages: pages() }));
  };
  cleanup(
    keymap.bind(
      { right: () => step(1), pagedown: () => step(1), space: () => step(1), left: () => step(-1), pageup: () => step(-1), escape: goBack },
      { when: "notEditing" },
    ),
  );
  const title = () => note.data()?.title ?? ready(docQuery, undefined)?.title ?? "";
  const notes = () => current()?.notes ?? "";
  const stageBounds = signal({ width: 0, height: 0 });
  const stageSize = computed(() => {
    const b = stageBounds();
    if (b.width <= 0 || b.height <= 0) return undefined;
    const byWidthH = (b.width * 9) / 16;
    if (byWidthH <= b.height) {
      return { width: Math.floor(b.width), height: Math.floor(byWidthH) };
    }
    return { width: Math.floor((b.height * 16) / 9), height: Math.floor(b.height) };
  });

  return (
    <View testID="presenter" accessibilityValue={{ now: at(), max: pages() }} class="h-full min-h-0 flex-1 bg-side">
      <View class="h-11 shrink-0 flex-row items-center gap-2 border-b border-line bg-page px-3">
        <IconButton icon="back" size={16} label={t("web.note.page.all")} testid="presenter-back" onClick={goBack} />
        <View class="h-4 w-px bg-line" />
        <Text class="min-w-0 flex-1 truncate text-sm font-semibold text-ink">{title()}</Text>
        <View class="flex-row items-center gap-1.5">
          <Text testID="presenter-clock" class="text-sm font-semibold text-ink tabular-nums">
            {elapsedText(now() - started())}
          </Text>
          <IconButton icon="refresh" size={16} label={t("web.base.form.reset")} testid="presenter-restart" onClick={() => started.set(now())} />
        </View>
      </View>

      <View class="min-h-0 flex-1 gap-4 p-4 md:flex-row">
        <View class="min-w-0 min-h-0 flex-1 gap-3">
          <View
            class="min-h-0 flex-1 items-center justify-center"
            onLayout={(e) => stageBounds.set({ width: e.bounds.size.width, height: e.bounds.size.height })}
          >
            <View
              testID="presenter-current"
              class={
                stageSize()
                  ? "overflow-hidden rounded-lg border border-line bg-page shadow-raise"
                  : "aspect-video w-full overflow-hidden rounded-lg border border-line bg-page shadow-raise"
              }
              style={stageSize()}
            >
              <Scroll class="min-h-0 flex-1" contentClass="min-h-full justify-center gap-4 p-10">
                <If when={current()}>
                  {(slide) => (
                    <>
                      <Text class="text-3xl leading-tight font-semibold text-ink">{slide().title}</Text>
                      <If when={slide().subtitle}>
                        <InlineRichText
                          text={slide().subtitle}
                          textClass="text-xl"
                          toneClass="text-muted"
                          containerClass="px-0"
                          notes={notesList()}
                          issues={issuesList()}
                          onOpenNote={openNote}
                          onOpenIssue={openIssue}
                        />
                      </If>
                      <View class="pt-2">
                        <PresenterBlockList
                          blocks={slide()
                            .blocks.filter((b) => b.type !== "heading" && !(b.type === "prose" && b.text === slide().subtitle))
                            .slice(0, 6)}
                          depth={0}
                          notes={notesList()}
                          issues={issuesList()}
                          onOpenNote={openNote}
                          onOpenIssue={openIssue}
                        />
                      </View>
                    </>
                  )}
                </If>
              </Scroll>
            </View>
          </View>
          <View class="shrink-0 flex-row flex-wrap items-center justify-between gap-2 px-0.5">
            <View class="flex-row items-center gap-1.5">
              <IconButton
                icon="previous"
                size={16}
                label={t("web.base.lightbox.prev")}
                testid="presenter-previous"
                disabled={at() === 0}
                onClick={() => step(-1)}
              />
              <If
                when={pages() > 0}
                else={
                  <Text testID="presenter-status" class="px-1 text-xs text-muted">
                    {statusText()}
                  </Text>
                }
              >
                <View class="min-w-14 items-center">
                  <Text testID="presenter-at" class="text-sm font-semibold text-ink tabular-nums">{`${at() + 1} / ${pages()}`}</Text>
                </View>
              </If>
              <IconButton
                icon="next"
                size={16}
                label={t("web.base.lightbox.next")}
                testid="presenter-next"
                disabled={at() >= pages() - 1}
                onClick={() => step(1)}
              />
              <View class="mx-1 h-4 w-px bg-line" />
              <Kbd size="md">←</Kbd>
              <Kbd size="md">→</Kbd>
              <Text class="text-xs text-faint">{t("web.base.shortcuts.say.flip")}</Text>
            </View>
            <View class="flex-row items-center gap-1.5">
              <Kbd size="md">Esc</Kbd>
              <Text class="text-xs text-faint">{t("web.note.page.all")}</Text>
            </View>
          </View>
        </View>

        <View class="min-h-0 shrink-0 gap-3 md:w-72 lg:w-80">
          <View class="gap-1.5">
            <View class="flex-row items-center justify-between gap-2 px-0.5">
              <Text class="text-xs font-semibold text-muted">{t("web.base.lightbox.next")}</Text>
              <If when={pages() > 0 && at() < pages() - 1}>
                <Text class="text-2xs text-faint tabular-nums">{`${at() + 2} / ${pages()}`}</Text>
              </If>
            </View>
            <If
              when={nextSlide()}
              else={
                <View class="aspect-video w-full items-center justify-center rounded-lg border border-dashed border-line bg-page">
                  <If when={pages() > 0}>
                    <Text class="text-xs text-faint">{t("web.note.doc.slidesCount", { n: pages() })}</Text>
                  </If>
                </View>
              }
            >
              {(slide) => (
                <View
                  testID="presenter-next-slide"
                  class="aspect-video w-full justify-center gap-1.5 overflow-hidden rounded-lg border border-line bg-page p-4 shadow-raise"
                >
                  <Text class="truncate text-base font-semibold text-ink">{slide().title}</Text>
                  <If when={slide().subtitle}>
                    <InlineRichText
                      text={slide().subtitle}
                      textClass="text-xs"
                      toneClass="text-muted"
                      containerClass="px-0"
                      notes={notesList()}
                      issues={issuesList()}
                      onOpenNote={openNote}
                      onOpenIssue={openIssue}
                    />
                  </If>
                </View>
              )}
            </If>
          </View>
          <If
            when={notes().trim() !== ""}
            else={
              <View class="shrink-0 flex-row items-center justify-between gap-2 rounded-lg border border-line bg-page px-3.5 py-2">
                <Text class="text-xs font-semibold text-muted">{t("web.note.page.rail")}</Text>
                <Text testID="presenter-notes" class="text-xs text-faint">
                  {pages() > 0 ? t("web.base.form.none") : ""}
                </Text>
              </View>
            }
          >
            <View class="min-h-0 flex-1 overflow-hidden rounded-lg border border-line bg-page">
              <View class="shrink-0 border-b border-line px-3.5 py-2">
                <Text class="text-xs font-semibold text-muted">{t("web.note.page.rail")}</Text>
              </View>
              <Scroll class="min-h-0 flex-1" contentClass="p-3.5">
                <Text testID="presenter-notes" class="text-sm leading-relaxed text-ink">
                  {notes()}
                </Text>
              </Scroll>
            </View>
          </If>
        </View>
      </View>
    </View>
  );
}

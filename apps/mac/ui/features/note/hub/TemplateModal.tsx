import { computed, effect, keymap, Scroll, signal, Text, untracked, View, type ViewRef } from "nsh";

import { t } from "@vibevalley/i18n";
import type { NoteType } from "@vibevalley/protocol";

import { Button } from "../../../design/Button";
import { Dialog } from "../../../design/Dialog";
import { SearchField } from "../../../design/Field";
import { Icon } from "../../../design/Icon";
import type { IconName } from "../../../design/icons";
import { Empty } from "../../../design/layout";
import { motionClass } from "../../../design/motion";
import { mix } from "../../../design/tone";
import { createAct } from "../../../infra/act";
import { ready, useQueryClient } from "../../../infra/query";
import { useRouter } from "../../../infra/router";
import { closeTemplatePicker, type ContentTemplateCategory, templatePickerState } from "../../../infra/state/contentNav";
import { isVdpEnabled, useVdpNode } from "../../../infra/vdpProbe";
import { noteTypeIcon, noteTypeLabel, useNotes } from "../NoteCard";
import {
  CONTENT_TEMPLATES,
  type ContentTemplate,
  createFromTemplate,
  type DeliverablePreviewKind,
  TEMPLATE_CATEGORIES,
  templateBadge,
  templateDesc,
  templateIcon,
  templateMatchesQuery,
  templateName,
  templateNoteType,
} from "./templates";

export function TemplateModal() {
  const state = () => templatePickerState.get();
  return (
    <If when={state()}>
      {(s) => (
        <Dialog
          open
          onClose={closeTemplatePicker}
          title={t("web.library.content.templates.title")}
          size="xl"
          height="fixed"
          scroll={false}
          testid="content-template-modal"
        >
          <TemplateModalBody initialCategory={untracked(() => s().category)} initialNoteType={untracked(() => s().noteType)} />
        </Dialog>
      )}
    </If>
  );
}

type TemplateTab = ContentTemplateCategory;

function categoryLabel(c: ContentTemplateCategory): string {
  switch (c) {
    case "doc":
    case "base":
    case "canvas":
    case "media":
      return noteTypeLabel(c);
    case "recommended":
    case "apps":
    case "engineering":
    case "ai":
      return t(`web.library.content.templates.cat.${c}`);
  }
}

function categoryIcon(c: ContentTemplateCategory): IconName {
  switch (c) {
    case "doc":
    case "base":
    case "canvas":
    case "media":
      return noteTypeIcon[c];
    case "recommended":
      return "pin";
    case "apps":
      return "devices";
    case "engineering":
      return "terminal";
    case "ai":
      return "generate";
  }
}

function matchesCategory(tpl: ContentTemplate, tab: ContentTemplateCategory): boolean {
  switch (tab) {
    case "recommended":
      return tpl.recommended;
    case "apps":
      return tpl.standaloneApp === true;
    case "engineering":
      return tpl.engineering === true;
    case "ai":
      return tpl.category === "ai";
    case "doc":
    case "base":
    case "canvas":
    case "media":
      return templateNoteType(tpl) === tab;
  }
}

function CategoryNavItem(props: {
  readonly category: ContentTemplateCategory;
  readonly count: number;
  readonly active: boolean;
  readonly dimmed: boolean;
  readonly onSelect: () => void;
}) {
  const label = () => categoryLabel(props.category);
  const testId = untracked(() => `content-template-category-${props.category}`);
  let rowRef: ViewRef | undefined;
  useVdpNode({
    testId,
    role: "radio",
    text: () => label(),
    getRef: () => rowRef,
    onPress: () => props.onSelect(),
  });
  return (
    <View
      ref={
        isVdpEnabled()
          ? (el) => {
              rowRef = el;
            }
          : undefined
      }
      role="radio"
      testID={testId}
      accessibilityLabel={label()}
      accessibilityState={{ selected: props.active }}
      onPress={() => props.onSelect()}
      class={`h-8 flex-row items-center gap-2 rounded-md px-2.5 focus-visible:outline-2 focus-visible:outline-focus ${
        props.dimmed ? "opacity-55" : ""
      } ${props.active ? "bg-selected" : "hover:bg-hover"}`}
    >
      <View class="size-4 shrink-0 items-center justify-center">
        <Icon name={categoryIcon(props.category)} size={14} tone={props.active ? "ink" : "muted"} />
      </View>
      <Text class={`min-w-0 flex-1 truncate text-xs font-medium ${props.active ? "text-ink" : "text-muted"}`}>{label()}</Text>
      <Text class="shrink-0 text-2xs text-faint tabular-nums">{String(props.count)}</Text>
    </View>
  );
}

function TemplateModalBody(props: { initialCategory: ContentTemplateCategory; initialNoteType?: NoteType | undefined }) {
  const queries = useQueryClient();
  const router = useRouter();
  const notes = useNotes(() => ({}));
  const act = createAct();
  const scopedType = untracked(() => props.initialNoteType);
  const initialTab: TemplateTab = scopedType ?? untracked(() => props.initialCategory);
  const selectedTab = signal<TemplateTab>(initialTab);
  const query = signal("");

  const hasQuery = computed(() => query().trim().length > 0);
  const filtered = computed(() => {
    const q = query().trim();
    const tab = selectedTab();
    return CONTENT_TEMPLATES.filter((tpl) => {
      if (!q && !matchesCategory(tpl, tab)) return false;
      return templateMatchesQuery(tpl, q);
    });
  });
  const hasFiltered = computed(() => filtered().length > 0);
  const categoryItems = TEMPLATE_CATEGORIES.map((c) => ({
    category: c,
    count: CONTENT_TEMPLATES.filter((tpl) => matchesCategory(tpl, c)).length,
  }));

  const pick = (tpl: ContentTemplate) => {
    if (act.busy()) return;
    const existingNoteTitles = (ready(notes, undefined) ?? []).filter((n) => n.noteType === "doc").map((n) => n.title);
    closeTemplatePicker();
    void act.run(() => createFromTemplate(tpl, { queries, router, existingNoteTitles }));
  };

  effect(() => keymap.bind("escape", closeTemplatePicker, { when: "always", overFocused: true }));

  return (
    <View class="min-h-0 flex-1 flex-row">
      <View
        testID="content-template-category"
        role="radiogroup"
        accessibilityLabel={t("web.library.content.templates.title")}
        class="w-44 shrink-0 border-r border-line bg-side p-2.5"
      >
        <Scroll class="min-h-0 flex-1" contentClass="gap-0.5">
          <Each of={categoryItems} key={(item) => item.category}>
            {(item) => (
              <CategoryNavItem
                category={item().category}
                count={item().count}
                active={!hasQuery() && selectedTab() === item().category}
                dimmed={hasQuery()}
                onSelect={() => {
                  query.set("");
                  selectedTab.set(item().category);
                }}
              />
            )}
          </Each>
        </Scroll>
      </View>

      <View class="min-h-0 min-w-0 flex-1 bg-page">
        <View class="h-12 shrink-0 flex-row items-center justify-between gap-3 border-b border-line px-4">
          <SearchField
            testid="content-template-search"
            autoFocus
            value={query()}
            onInput={(v) => query.set(v)}
            onKeyPress={(key) => {
              if (key === "Escape" || key === "escape") closeTemplatePicker();
            }}
            onSubmit={() => {
              const first = filtered().at(0);
              if (first !== undefined) pick(first);
            }}
            placeholder={t("web.library.content.templates.search")}
            label={t("web.library.content.templates.search")}
            class="w-72 max-w-full"
          />
          <View class="shrink-0 flex-row items-center gap-2">
            <If
              when={hasQuery()}
              else={<Text class="text-xs font-medium text-muted tabular-nums">{`${categoryLabel(selectedTab())} · ${filtered().length}`}</Text>}
            >
              <Text testID="content-template-search-count" class="text-xs text-muted tabular-nums">
                {t("web.library.content.templates.searchCount", { n: filtered().length })}
              </Text>
            </If>
          </View>
        </View>

        <Scroll class="min-h-0 flex-1" contentClass="p-4">
          <If
            when={hasFiltered()}
            else={
              <View class="py-6">
                <Empty
                  variant="filtered"
                  compact
                  icon="search"
                  action={
                    <Button
                      size="compact"
                      onPress={() => {
                        query.set("");
                      }}
                    >
                      {t("web.agent.list.clearFilter")}
                    </Button>
                  }
                >
                  {t("web.library.content.templates.empty")}
                </Empty>
              </View>
            }
          >
            <View class="grid grid-cols-2 gap-3 lg:grid-cols-3">
              <Each of={filtered()} key={(tpl) => tpl.id}>
                {(tpl) => (
                  <View
                    role="button"
                    testID={`content-template-${tpl().id}`}
                    accessibilityLabel={templateName(tpl())}
                    disabled={act.busy()}
                    onPress={() => pick(tpl())}
                    class={`group overflow-hidden rounded-lg border border-line bg-page ${motionClass("transition-transform duration-120 ease-out")} hover:border-faint hover:shadow-raise active:translate-y-px focus-visible:outline-2 focus-visible:outline-focus`}
                  >
                    <TemplatePreview tpl={tpl()} />
                    <View class="gap-1 p-3">
                      <View class="flex-row items-center gap-2">
                        <View class="size-4 shrink-0 items-center justify-center">
                          <Icon name={templateIcon(tpl())} size={14} tone="muted" />
                        </View>
                        <Text class="min-w-0 flex-1 truncate text-sm font-semibold text-ink">{templateName(tpl())}</Text>
                      </View>
                      <Text class="line-clamp-2 text-xs leading-snug text-muted">{templateDesc(tpl())}</Text>
                    </View>
                  </View>
                )}
              </Each>
            </View>
          </If>
        </Scroll>
      </View>
    </View>
  );
}

function TemplatePreview(props: { tpl: ContentTemplate }) {
  const tpl = () => props.tpl;
  return (
    <View class="relative h-24 w-full items-center justify-center border-b border-line bg-side px-4 py-2.5">
      <If when={tpl().kind === "note"}>
        <View class="h-full w-full justify-center gap-1.5 rounded-sm border border-line bg-page px-3 py-2">
          <View class="flex-row items-center gap-1.5">
            <View class="size-1.5 rounded-full bg-accent" />
            <View class="h-1.5 w-20 rounded-xs bg-ink opacity-70" />
          </View>
          <View class="flex-row items-center gap-1.5 pl-3">
            <View class="size-1.5 rounded-full bg-faint" />
            <View class="h-1.5 w-24 rounded-xs bg-muted opacity-50" />
          </View>
          <View class="flex-row items-center gap-1.5 pl-3">
            <View class="size-2 rounded-xs border border-accent" />
            <View class="h-1.5 w-16 rounded-xs bg-muted opacity-50" />
          </View>
        </View>
      </If>

      <If when={tpl().kind === "whiteboard"}>
        <View class="h-full w-full flex-row items-center justify-center gap-2">
          <View class="h-9 w-12 justify-center gap-1 rounded-sm border border-line bg-page p-1.5">
            <View class="h-1 w-6 rounded-xs bg-ink opacity-65" />
            <View class="h-1 w-8 rounded-xs bg-faint opacity-45" />
          </View>
          <View class="h-0.5 w-3 bg-accent" />
          <View class="h-10 w-13 justify-center gap-1 rounded-sm border border-leaf bg-ok-soft p-1.5">
            <View class="h-1 w-7 rounded-xs bg-ok-ink opacity-80" />
            <View class="h-1 w-9 rounded-xs bg-ok-ink opacity-45" />
          </View>
          <View class="h-0.5 w-3 bg-water" />
          <View class="h-9 w-12 justify-center gap-1 rounded-sm border p-1.5" style={{ backgroundColor: mix("water", 0.14), borderColor: mix("water", 0.45) }}>
            <View class="h-1 w-6 rounded-xs bg-water opacity-80" />
            <View class="h-1 w-8 rounded-xs bg-water opacity-45" />
          </View>
        </View>
      </If>

      <If when={tpl().kind === "deliverable"}>
        <DeliverablePreview tpl={tpl()} />
      </If>

      <If when={tpl().kind === "ai"}>
        <View class="flex-row items-center gap-2.5 rounded-md border border-line bg-page px-3.5 py-2">
          <View class="size-7 items-center justify-center rounded-md bg-ok-soft">
            <Icon name={templateIcon(tpl())} size={16} tone="ok-ink" />
          </View>
          <View class="gap-1">
            <View class="h-1.5 w-14 rounded-xs bg-ink opacity-70" />
            <View class="h-1.5 w-10 rounded-xs bg-accent opacity-60" />
          </View>
        </View>
      </If>

      <View class="absolute top-1.5 right-1.5 flex-row items-center gap-1">
        <If when={tpl().standaloneApp === true}>
          <View class="size-5 items-center justify-center rounded-sm border border-line bg-page">
            <Icon name="devices" size={12} tone="accent" />
          </View>
        </If>
        <View class="rounded-sm border border-line bg-page px-1.5 py-0.5">
          <Text class="text-2xs font-medium text-muted">{templateBadge(tpl())}</Text>
        </View>
      </View>
    </View>
  );
}

function DeliverablePreview(props: { tpl: ContentTemplate }) {
  const previewKind = (): DeliverablePreviewKind => (props.tpl.kind === "deliverable" ? props.tpl.previewShape : "document");
  return (
    <View class="h-full w-full items-center justify-center">
      <If when={previewKind() === "design-system"}>
        <View class="flex-row items-center gap-1.5 rounded-sm border border-line bg-page px-3 py-2">
          <View class="size-7 rounded-sm bg-accent" />
          <View class="size-7 rounded-sm bg-wheat" />
          <View class="size-7 rounded-sm bg-water" />
          <View class="size-7 rounded-sm bg-berry" />
        </View>
      </If>
      <If when={previewKind() === "dashboard"}>
        <View class="h-full w-full gap-1.5">
          <View class="flex-row gap-1.5">
            <View class="h-5 flex-1 justify-center rounded-sm border border-line bg-page px-1.5">
              <View class="h-1.5 w-6 rounded-xs bg-accent" />
            </View>
            <View class="h-5 flex-1 justify-center rounded-sm border border-line bg-page px-1.5">
              <View class="h-1.5 w-7 rounded-xs bg-water" />
            </View>
            <View class="h-5 flex-1 justify-center rounded-sm border border-line bg-page px-1.5">
              <View class="h-1.5 w-5 rounded-xs bg-wheat" />
            </View>
          </View>
          <View class="flex-1 flex-row items-end gap-1.5 rounded-sm border border-line bg-page px-2 py-1.5">
            <View class="h-3 flex-1 rounded-xs bg-ok-soft" />
            <View class="h-5 flex-1 rounded-xs bg-accent opacity-70" />
            <View class="h-3.5 flex-1 rounded-xs bg-ok-soft" />
            <View class="h-6 flex-1 rounded-xs bg-accent" />
          </View>
        </View>
      </If>
      <If when={previewKind() === "slides"}>
        <View class="h-full w-44 justify-center gap-1.5 rounded-sm border border-line bg-page px-3 py-2">
          <View class="h-1.5 w-10 rounded-xs bg-accent" />
          <View class="h-2 w-24 rounded-xs bg-ink opacity-75" />
          <View class="h-1.5 w-20 rounded-xs bg-faint opacity-50" />
        </View>
      </If>
      <If when={previewKind() === "design"}>
        <View class="h-full w-full flex-row items-center justify-center gap-2">
          <View class="h-full w-20 gap-1 rounded-sm border border-line bg-page p-1.5">
            <View class="h-3 rounded-xs bg-selected" />
            <View class="h-1.5 w-10 rounded-xs bg-faint opacity-50" />
          </View>
          <View class="h-full w-20 gap-1 rounded-sm border border-accent bg-page p-1.5">
            <View class="h-3 rounded-xs bg-ok-soft" />
            <View class="h-1.5 w-10 rounded-xs bg-accent opacity-70" />
          </View>
        </View>
      </If>
      <If when={previewKind() === "motion"}>
        <View class="h-full w-44 items-center justify-center gap-2 rounded-sm border border-line bg-page px-3 py-2">
          <View class="size-6 items-center justify-center rounded-full bg-accent">
            <Icon name="play" size={12} tone="page" />
          </View>
          <View class="h-1.5 w-full overflow-hidden rounded-full bg-selected">
            <View class="h-full w-18 rounded-full bg-wheat" />
          </View>
        </View>
      </If>
      <If when={previewKind() === "prototype"}>
        <View class="h-full w-44 overflow-hidden rounded-sm border border-line bg-page">
          <View class="h-3.5 flex-row items-center gap-1 bg-selected px-2">
            <View class="size-1.5 rounded-full bg-berry opacity-75" />
            <View class="size-1.5 rounded-full bg-wheat opacity-75" />
            <View class="size-1.5 rounded-full bg-leaf opacity-75" />
          </View>
          <View class="flex-1 items-center justify-center gap-1.5 px-3">
            <View class="h-2 w-24 rounded-xs bg-ink opacity-70" />
            <View class="h-3 w-16 rounded-xs bg-accent" />
          </View>
        </View>
      </If>
      <If when={previewKind() === "diagram"}>
        <View class="h-full w-full flex-row items-center justify-center gap-1.5">
          <View class="h-8 w-11 items-center justify-center rounded-sm border border-line bg-page">
            <View class="h-1.5 w-6 rounded-xs bg-ink opacity-70" />
          </View>
          <View class="h-0.5 w-3 bg-accent" />
          <View class="h-8 w-11 items-center justify-center rounded-sm border border-accent bg-ok-soft">
            <View class="h-1.5 w-6 rounded-xs bg-ok-ink opacity-80" />
          </View>
          <View class="h-0.5 w-3 bg-water" />
          <View class="h-8 w-11 items-center justify-center rounded-sm border border-line bg-page">
            <View class="h-1.5 w-6 rounded-xs bg-water opacity-80" />
          </View>
        </View>
      </If>
      <If when={previewKind() === "sheet"}>
        <View class="h-full w-44 justify-center gap-1 rounded-sm border border-line bg-page p-2">
          <View class="flex-row gap-1 border-b border-line pb-1">
            <View class="h-1.5 flex-1 rounded-xs bg-accent opacity-75" />
            <View class="h-1.5 flex-1 rounded-xs bg-ink opacity-60" />
            <View class="h-1.5 flex-1 rounded-xs bg-ink opacity-60" />
          </View>
          <View class="flex-row gap-1">
            <View class="h-1.5 flex-1 rounded-xs bg-faint opacity-50" />
            <View class="h-1.5 flex-1 rounded-xs bg-faint opacity-45" />
            <View class="h-1.5 flex-1 rounded-xs bg-ok-soft" />
          </View>
          <View class="flex-row gap-1">
            <View class="h-1.5 flex-1 rounded-xs bg-faint opacity-50" />
            <View class="h-1.5 flex-1 rounded-xs bg-faint opacity-45" />
            <View class="h-1.5 flex-1 rounded-xs bg-wheat opacity-65" />
          </View>
        </View>
      </If>
      <If when={previewKind() === "storyboard"}>
        <View class="h-full w-full flex-row items-center justify-center gap-1.5">
          <View class="h-12 w-13 justify-between rounded-sm border border-line bg-page p-1">
            <View class="h-6 rounded-xs bg-selected" />
            <View class="h-1 w-6 rounded-xs bg-faint opacity-50" />
          </View>
          <View class="h-12 w-13 justify-between rounded-sm border border-accent bg-page p-1">
            <View class="h-6 rounded-xs bg-ok-soft" />
            <View class="h-1 w-7 rounded-xs bg-accent opacity-70" />
          </View>
          <View class="h-12 w-13 justify-between rounded-sm border border-line bg-page p-1">
            <View class="h-6 rounded-xs bg-selected" />
            <View class="h-1 w-6 rounded-xs bg-faint opacity-50" />
          </View>
        </View>
      </If>
      <If when={previewKind() === "document"}>
        <View class="h-full w-44 justify-center gap-1.5 rounded-sm border border-line bg-page px-3 py-2">
          <View class="h-2 w-20 rounded-xs bg-ink opacity-75" />
          <View class="h-1.5 w-32 rounded-xs bg-faint opacity-50" />
          <View class="h-1.5 w-24 rounded-xs bg-faint opacity-50" />
          <View class="h-2.5 w-full rounded-xs bg-ok-soft" />
        </View>
      </If>
    </View>
  );
}

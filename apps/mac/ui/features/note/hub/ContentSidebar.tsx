import { Picker, Scroll, signal, Text, untracked, View, type ViewRef } from "nsh";
import { MenuItem, MenuSeparator } from "nsh/base";
import { z } from "zod";

import { t } from "@vibevalley/i18n";
import { type NoteId, NOTE_TYPES, type NoteType } from "@vibevalley/protocol";
import { noteId } from "@vibevalley/protocol/schema";
import type { ThemeTone } from "@vibevalley/ui/components";

import { Icon } from "../../../design/Icon";
import { IconButton } from "../../../design/IconButton";
import type { IconName } from "../../../design/icons";
import { Menu } from "../../../design/Menu";
import { motionClass, popupTransition } from "../../../design/motion";
import { readFiles } from "../../../design/picked";
import { Bubble } from "../../../design/Tip";
import { toast } from "../../../design/toasts";
import { createAct } from "../../../infra/act";
import { attachmentData } from "../../../infra/attachment";
import { mutateEndpoint, ready, useQueryClient } from "../../../infra/query";
import { useLocation, useRouter } from "../../../infra/router";
import { createMemo } from "../../../infra/solid";
import {
  activeNoteType,
  type ContentBucket,
  contentBrowseBucket,
  contentFocusMediaId,
  contentSidebarOpen,
  openContentSearch,
  openTemplatePicker,
  pinnedKeys,
  templatePickerContextFor,
} from "../../../infra/state/contentNav";
import { defineStored } from "../../../infra/state/stored";
import { isVdpEnabled, useVdpNode } from "../../../infra/vdpProbe";
import { noteHref, noteIcon, noteTypeIcon, noteTypeLabel, useNotes } from "../NoteCard";
import { PageTree } from "../PageTree";
import { uploadNoteOrMediaEntries } from "../store";

const pinnedSectionOpen = defineStored("content.sidebar.pinned", z.boolean(), true);
const menuPopupClass = `min-w-44 gap-0.5 rounded-lg border border-line bg-elevated p-1 shadow-float ${motionClass("transition-opacity duration-120 ease-out")}`;
import { menuRowClass } from "../../../design/MenuRow";

const rowClass = (active: boolean) =>
  ["h-7 flex-row items-center gap-2 rounded-md px-2 focus-visible:outline-2 focus-visible:outline-focus", active ? "bg-selected" : "hover:bg-hover"].join(" ");

export function ContentSidebar() {
  const router = useRouter();
  const location = useLocation();
  const queries = useQueryClient();
  const act = createAct((msg) => toast(msg, "bad"));
  const newMenuOpen = signal(false);

  const notes = useNotes(() => ({}));
  const allNotes = createMemo(() => ready(notes, undefined) ?? []);

  const inBrowse = createMemo(() => location().pathname === "/library" || location().pathname.startsWith("/library/"));
  const activeNoteId = createMemo((): NoteId | undefined => {
    const p = location().pathname;
    if (!p.startsWith("/notes/")) return undefined;
    const first = p.slice("/notes/".length).split("/")[0]?.trim();
    return first ? noteId(first) : undefined;
  });
  const bucket = () => contentBrowseBucket();

  const pinnedNotes = createMemo(() => {
    const pinnedSet = new Set(pinnedKeys());
    return allNotes().filter((n) => pinnedSet.has(`note:${n.id}`));
  });

  const openLibrary = (next: ContentBucket = { kind: "recent" }) => {
    contentBrowseBucket.set(next);
    if (!inBrowse()) router.navigate("/library");
  };

  const createQuick = (noteType: NoteType) => {
    newMenuOpen.set(false);
    if (act.busy()) return;
    void act.run(async () => {
      const made = await mutateEndpoint(queries, "note.create", { title: noteTypeLabel(noteType), noteType });
      router.navigate(noteHref(made.id));
    });
  };

  const openMake = () => {
    newMenuOpen.set(false);
    const b = bucket();
    const makeKind = b.kind === "media" && b.fileKind === "audio" ? "audio" : "image";
    router.navigate(`/library?make=${makeKind}`);
  };

  const uploadFiles = () => {
    newMenuOpen.set(false);
    if (act.busy()) return;
    void act.run(async () => {
      const chosenFiles = readFiles(await Picker.pickFiles({ multiple: true }));
      if (chosenFiles.length === 0) return;
      const { lastNote, lastMedia } = await uploadNoteOrMediaEntries(
        chosenFiles.map((file) => ({ name: file.name, type: file.type, data: attachmentData(file) })),
        queries,
      );
      if (lastNote !== undefined && lastMedia === undefined) {
        router.navigate(noteHref(lastNote.id));
      }
      if (lastMedia !== undefined) {
        contentFocusMediaId.set(lastMedia.attachment.id);
        if (!inBrowse()) router.navigate("/library");
      }
    });
  };

  let newBtnRef: ViewRef | undefined;
  useVdpNode({
    testId: "content-new-btn",
    role: "button",
    text: () => t("web.library.content.new"),
    getRef: () => newBtnRef,
    onPress: () => newMenuOpen.set(!untracked(newMenuOpen)),
  });

  return (
    <View testID="content-sidebar" accessibilityLabel={t("web.library.content.title")} class="h-full w-60 shrink-0 border-r border-line bg-side">
      <View desktop={{ windowDrag: true }} class="h-11 shrink-0 flex-row items-center gap-1.5 border-b border-line px-2.5">
        <IconButton
          icon="sidebar"
          size={16}
          label={t("web.library.content.sidebarToggle")}
          testid="content-sidebar-toggle"
          pressed={contentSidebarOpen.get()}
          onClick={() => contentSidebarOpen.update((open) => !open)}
        />
        <Text role="header" class="min-w-0 flex-1 truncate text-sm font-semibold text-ink">
          {t("web.library.content.title")}
        </Text>
        <IconButton
          icon="search"
          size={16}
          label={`${t("web.library.content.searchAll")} (⌘F)`}
          testid="content-search-btn"
          onClick={() => openContentSearch()}
        />
        <Menu
          open={newMenuOpen()}
          onOpenChange={(e) => newMenuOpen.set(e.open)}
          placement="bottom"
          align="end"
          offset={4}
          popupClass={menuPopupClass}
          popupStartingClass={popupTransition("opacity-0")}
          trigger={
            <View
              ref={
                isVdpEnabled()
                  ? (el) => {
                      newBtnRef = el;
                    }
                  : undefined
              }
              role="button"
              testID="content-new-btn"
              accessibilityLabel={`${t("web.library.content.new")} (⌘N)`}
              tooltip={<Bubble text={`${t("web.library.content.new")} (⌘N)`} />}
              class="h-7 shrink-0 flex-row items-center justify-center gap-1 rounded-md border border-accent bg-accent px-2.5 hover:border-accent-hover hover:bg-accent-hover focus-visible:outline-2 focus-visible:outline-focus"
            >
              <Icon name="add" size={13} tone="page" />
              <Text class="text-xs font-medium text-page">{t("web.library.content.new")}</Text>
            </View>
          }
        >
          <Each of={NOTE_TYPES} key={(nt) => nt}>
            {(nt) => (
              <MenuItem testID={`content-new-${nt()}`} disabled={act.busy()} onSelect={() => createQuick(nt())} class={menuRowClass}>
                <Icon name={noteTypeIcon[nt()]} size={13} tone="muted" />
                <Text class="min-w-0 flex-1 truncate text-xs text-ink">{noteTypeLabel(nt())}</Text>
              </MenuItem>
            )}
          </Each>
          <MenuSeparator class="my-1 h-px bg-line" />
          <MenuItem
            testID="content-new-from-template"
            onSelect={() => {
              newMenuOpen.set(false);
              openTemplatePicker(templatePickerContextFor(bucket(), inBrowse() ? undefined : activeNoteType()));
            }}
            class={menuRowClass}
          >
            <Icon name="skill" size={13} tone="accent" />
            <Text class="min-w-0 flex-1 truncate text-xs text-ink">{t("web.library.content.newFromTemplate")}</Text>
          </MenuItem>
          <MenuItem testID="content-new-make" disabled={act.busy()} onSelect={() => openMake()} class={menuRowClass}>
            <Icon name="generate" size={13} tone="muted" />
            <Text class="min-w-0 flex-1 truncate text-xs text-ink">{t("web.library.make")}</Text>
          </MenuItem>
          <MenuItem testID="content-new-upload" disabled={act.busy()} onSelect={() => uploadFiles()} class={menuRowClass}>
            <Icon name="upload" size={13} tone="muted" />
            <Text class="min-w-0 flex-1 truncate text-xs text-ink">{t("web.library.upload")}</Text>
          </MenuItem>
        </Menu>
      </View>

      <Scroll class="min-h-0 flex-1" contentClass="gap-2 p-2 pb-4">
        <NavRow
          testID="content-nav-notes-all"
          icon="catalog"
          label={t("web.library.content.recent")}
          active={inBrowse()}
          onPress={() => openLibrary({ kind: "recent" })}
        />

        <If when={pinnedNotes().length > 0}>
          <View testID="content-pinned-section" class="gap-0.5">
            <View
              role="button"
              testID="content-pinned-toggle"
              accessibilityLabel={t("web.library.content.pinned")}
              accessibilityState={{ expanded: pinnedSectionOpen.get() }}
              onPress={() => pinnedSectionOpen.update((open) => !open)}
              class="h-7 flex-row items-center gap-2 rounded-md px-2 hover:bg-hover focus-visible:outline-2 focus-visible:outline-focus"
            >
              <View class="size-4 shrink-0 items-center justify-center">
                <Icon name="pin" size={13} tone="wheat" />
              </View>
              <Text class="min-w-0 flex-1 truncate text-xs font-semibold text-muted">{t("web.library.content.pinned")}</Text>
              <Text class="shrink-0 text-2xs text-faint tabular-nums">{String(pinnedNotes().length)}</Text>
              <Icon name={pinnedSectionOpen.get() ? "choose" : "expand"} size={11} tone="faint" />
            </View>
            <If when={pinnedSectionOpen.get()}>
              <View class="gap-0.5">
                <Each of={pinnedNotes()} key={(n) => n.id}>
                  {(n) => {
                    const active = () => activeNoteId() === n().id;
                    return (
                      <View
                        role="button"
                        testID={`content-pinned-note-${n().id}`}
                        accessibilityLabel={n().title}
                        accessibilityState={{ selected: active() }}
                        onPress={() => router.navigate(noteHref(n().id))}
                        class={`h-7 flex-row items-center gap-2 rounded-md px-2 focus-visible:outline-2 focus-visible:outline-focus ${
                          active() ? "bg-selected" : "hover:bg-hover"
                        }`}
                      >
                        <View class="size-4 shrink-0 items-center justify-center">
                          <Icon name={noteIcon(n())} size={13} tone={active() ? "ink" : "muted"} />
                        </View>
                        <Text class={`min-w-0 flex-1 truncate text-xs font-medium ${active() ? "text-ink" : "text-muted"}`}>{n().title}</Text>
                      </View>
                    );
                  }}
                </Each>
              </View>
            </If>
          </View>
        </If>

        <View class="my-0.5 h-px bg-line" />

        <PageTree
          embedded
          notes={allNotes()}
          activeId={activeNoteId()}
          onSelect={(id) => router.navigate(noteHref(id))}
          onCreated={(n) => router.navigate(noteHref(n.id))}
          onMoved={(n) => router.navigate(noteHref(n.id))}
        />
      </Scroll>
    </View>
  );
}

function NavRow(props: {
  testID: string;
  icon: IconName;
  iconTone?: ThemeTone | undefined;
  label: string;
  count?: number;
  active: boolean;
  onPress: () => void;
}) {
  let rowRef: ViewRef | undefined;
  const vdpTestId = untracked(() => props.testID);
  useVdpNode({
    testId: vdpTestId,
    role: "button",
    text: () => props.label,
    getRef: () => rowRef,
    onPress: () => props.onPress(),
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
      role="button"
      testID={props.testID}
      accessibilityLabel={props.label}
      accessibilityState={{ selected: props.active }}
      onPress={() => props.onPress()}
      class={rowClass(props.active)}
    >
      <View class="size-4 shrink-0 items-center justify-center">
        <Icon name={props.icon} size={14} tone={props.iconTone ?? (props.active ? "ink" : "muted")} />
      </View>
      <Text class={`min-w-0 flex-1 truncate text-sm font-medium ${props.active ? "text-ink" : "text-muted"}`}>{props.label}</Text>
      <If when={(props.count ?? 0) > 0}>
        <Text class="shrink-0 text-2xs text-faint tabular-nums">{String(props.count ?? 0)}</Text>
      </If>
    </View>
  );
}

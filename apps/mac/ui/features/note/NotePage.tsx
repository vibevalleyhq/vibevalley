import { computed, effect, signal, Text, untracked, View, type JSX } from "nsh";
import { Input, MenuItem, MenuSeparator } from "nsh/base";
import { z } from "zod";

import { t } from "@vibevalley/i18n";
import {
  type DocBlock,
  type DocView,
  type IssueId,
  type Note,
  type NoteHistoryPreviewResult,
  NOTE_TYPES,
  type NoteId,
  type NoteType,
  type Suggestion,
  type SuggestionId,
} from "@vibevalley/protocol";
import { DocBlock as DocBlockSchema, noteId } from "@vibevalley/protocol/schema";

import { Button } from "../../design/Button";
import { ConfirmDialog } from "../../design/ConfirmButton";
import { NoteStudioArt } from "../../design/EmptyArt";
import { Icon } from "../../design/Icon";
import { IconButton } from "../../design/IconButton";
import { Banner, Empty, PageHeader } from "../../design/layout";
import { Menu } from "../../design/Menu";
import { motionClass, popupTransition } from "../../design/motion";
import { SkeletonBar, SkeletonLines, useDelayedBusy } from "../../design/Skeleton";
import { Tag } from "../../design/Tag";
import { Bubble } from "../../design/Tip";
import { toast } from "../../design/toasts";
import { verb } from "../../design/verbs";
import { newSendKey, reasonOf } from "../../infra/api";
import { Keyed } from "../../infra/base/dom";
import { encodeJsonFile, parseJsonSafe } from "../../infra/base/json";
import { useBoardSlice } from "../../infra/frame";
import { followNote } from "../../infra/gateway";
import { currentHost } from "../../infra/host";
import { ready, resourceTag, useAgents, useEndpointMutation, useQuery, useQueryClient } from "../../infra/query";
import { useRouter, useSearch } from "../../infra/router";
import { activeNoteType, contentSidebarOpen, isPinned, openTemplatePicker, togglePinned } from "../../infra/state/contentNav";
import { BlockDocView } from "./BlockDocView";
import { CollabToolbar } from "./CollabToolbar";
import { exportNoteHtml, exportNoteLongPng, exportNotePdf } from "./exportNote";
import { HistoryPanel } from "./HistoryPanel";
import { InstallAppletModal, useInstalledNoteApplet } from "./InstallAppletModal";
import { kindLabel, noteHref, noteIcon, noteTypeIcon, noteTypeLabel, useNote, useNotes } from "./NoteCard";
import { NoteDirectoryView } from "./NoteDirectoryView";
import { presenterHref } from "./slides";
import {
  createBaseHostActions,
  exportNoteDirectory,
  noteBaseQuery,
  noteDocQuery,
  noteLinksQuery,
  useNotePresence,
  useNoteSuggestions,
  useReportViewContext,
} from "./store";
import { isOwnSuggestionAuthor, suggestionAuthorName } from "./suggestionAuthor";
import { BaseView } from "./views/BaseView";
import { CanvasView } from "./views/CanvasView";
import { MediaView } from "./views/MediaView";

type NoteChat = (props: {
  channel?: string | undefined;
  issue?: string | undefined;
  point?: number | undefined;
  onClose?: (() => void) | undefined;
}) => JSX.Element;

const menuPopupClass = `min-w-48 gap-0.5 rounded-lg border border-line bg-elevated p-1 shadow-float ${motionClass("transition-opacity duration-120 ease-out")}`;
import { menuRowClass } from "../../design/MenuRow";
const menuSeparatorClass = "my-1 h-px bg-line";

function NoteSkeleton() {
  return (
    <View testID="note-skeleton" accessibilityState={{ busy: true }} class="min-h-0 flex-1 bg-page">
      <View class="h-11 flex-row items-center gap-2 border-b border-line px-4">
        <SkeletonBar class="h-4 w-48 rounded-sm" />
      </View>
      <View class="mx-auto w-full max-w-3xl gap-4 px-6 py-7">
        <SkeletonBar class="h-7 w-64 rounded-md" />
        <SkeletonLines rows={["92%", "78%", "85%", "60%", "88%", "45%"]} gap="md" />
      </View>
    </View>
  );
}

/** Main workspace route for `/notes` and `/notes/:id`. */
export function NotePage(props: { rest: string; chat: NoteChat }) {
  const router = useRouter();
  const search = useSearch();
  const createNoteMut = useEndpointMutation("note.create", { awaitInvalidation: false });

  const notesRes = useNotes(() => ({}));
  const notesList = computed(() => ready(notesRes, []));

  const selectedId = computed((): NoteId | undefined => {
    const clean = props.rest.replace(/^\/+|\/+$/gu, "");
    const first = clean.split("/")[0]?.trim();
    return first ? noteId(first) : undefined;
  });

  const versionParam = computed((): number | undefined => {
    const raw = Number(search().get("v"));
    return Number.isFinite(raw) && raw > 0 ? Math.floor(raw) : undefined;
  });

  const createQuick = async (noteType: NoteType) => {
    const made = await createNoteMut.mutate({ title: noteTypeLabel(noteType), noteType });
    if (!made) return;
    router.navigate(noteHref(made.id));
  };

  return (
    <View testID="notes" class="h-full min-h-0 min-w-0 flex-1 flex-row overflow-hidden bg-page">
      <View class="min-h-0 min-w-0 flex-1">
        <If
          when={selectedId()}
          else={
            <View class="min-h-0 flex-1">
              <PageHeader class="bg-page">
                <If when={!contentSidebarOpen.get()}>
                  <IconButton
                    icon="sidebar"
                    size={16}
                    label={t("web.library.content.sidebarToggle")}
                    testid="content-sidebar-toggle"
                    onClick={() => contentSidebarOpen.set(true)}
                  />
                </If>
                <Text role="header" class="text-sm font-semibold text-ink">
                  {t("web.note.page.all")}
                </Text>
              </PageHeader>
              <View class="flex-1 items-center justify-center p-8">
                <Empty
                  icon="notes"
                  variant="firstRun"
                  testid="notes-empty"
                  illustration={<NoteStudioArt />}
                  title={t("web.note.page.all")}
                  description={t("web.note.page.none")}
                  shortcut="⌘N"
                  action={
                    <View class="w-full max-w-md items-center gap-3 pt-1">
                      <View class="grid w-full grid-cols-2 gap-2">
                        <Each of={NOTE_TYPES} key={(nt) => nt}>
                          {(nt) => (
                            <View
                              role="button"
                              testID={`notes-empty-create-${nt()}`}
                              accessibilityLabel={noteTypeLabel(nt())}
                              disabled={createNoteMut.pending()}
                              onPress={() => void createQuick(nt())}
                              class="flex-row items-center gap-2.5 rounded-lg border border-line bg-page px-3 py-2 hover:border-faint hover:bg-hover focus-visible:outline-2 focus-visible:outline-focus"
                            >
                              <View class="size-7 shrink-0 items-center justify-center rounded-md bg-side">
                                <Icon name={noteTypeIcon[nt()]} size={15} tone="accent" />
                              </View>
                              <View class="min-w-0 flex-1">
                                <Text class="truncate text-xs font-semibold text-ink">{noteTypeLabel(nt())}</Text>
                                <Text class="truncate text-2xs text-muted">{t(`web.library.content.noteTypeHint.${nt()}`)}</Text>
                              </View>
                            </View>
                          )}
                        </Each>
                      </View>
                      <Button tone="primary" size="compact" icon="skill" onPress={() => openTemplatePicker("recommended")}>
                        {t("web.library.content.templates.title")}
                      </Button>
                    </View>
                  }
                />
              </View>
            </View>
          }
        >
          {(id) => <Keyed key={id()}>{() => <NoteDetailSlot id={id()} versionParam={versionParam()} notes={notesList()} chat={props.chat} />}</Keyed>}
        </If>
      </View>
    </View>
  );
}

function NoteDetailSlot(props: { id: NoteId; versionParam: number | undefined; notes: readonly Note[]; chat: NoteChat }) {
  const router = useRouter();
  const noteRes = useNote(() => props.id);
  const busy = useDelayedBusy(() => noteRes.status() === "pending");

  const loaded = computed(() => ready(noteRes, undefined));
  const failedReason = computed(() => (noteRes.error() !== undefined ? reasonOf(noteRes.error()) : undefined));

  effect(() => {
    const n = loaded();
    if (n !== undefined) activeNoteType.set(n.noteType);
  });

  return (
    <If
      when={loaded()}
      else={
        <If
          when={failedReason()}
          else={
            <If when={busy()}>
              <NoteSkeleton />
            </If>
          }
        >
          {() => (
            <View class="min-h-0 flex-1 items-center justify-center bg-page p-6">
              <View class="items-center gap-3">
                <Empty icon="notes">{t("web.note.page.gone")}</Empty>
                <Button testID="note-back-library" size="compact" onPress={() => router.navigate("/library")}>
                  {t("web.note.page.backToLibrary")}
                </Button>
              </View>
            </View>
          )}
        </If>
      }
    >
      {(note) => <NoteDetailView note={note()} versionParam={props.versionParam} notes={props.notes} chat={props.chat} />}
    </If>
  );
}

function NoteDetailView(props: { note: Note; versionParam: number | undefined; notes: readonly Note[]; chat: NoteChat }) {
  const agentsQuery = useAgents();
  const queries = useQueryClient();
  const router = useRouter();
  const board = useBoardSlice();

  const showFiles = signal(false);
  const historyOpen = signal(false);
  const railOpen = signal(false);
  const menuOpen = signal(false);
  const appletOpen = signal(false);
  const deleteOpen = signal(false);
  const savedAt = signal<number | undefined>(undefined);
  const activeSheetId = signal<string | undefined>(undefined);
  const activeViewId = signal<string | undefined>(undefined);
  const baseQuery = signal("");

  const writeDocMut = useEndpointMutation("note.file.write", {
    awaitInvalidation: false,
    onSuccess: () => savedAt.set(Date.now()),
  });
  const appendBlockMut = useEndpointMutation("note.doc.appendBlock", {
    awaitInvalidation: false,
    onSuccess: () => savedAt.set(Date.now()),
  });
  const createIssueMut = useEndpointMutation("issue.create", {
    awaitInvalidation: false,
    onSuccess: () => {
      toast(t("web.library.content.issueCreated"));
    },
  });
  const updateNoteMut = useEndpointMutation("note.update", { awaitInvalidation: false });
  const saveVersionMut = useEndpointMutation("note.version.create", {
    awaitInvalidation: false,
    onSuccess: (updated) => {
      toast(t("web.note.edit.saved", { version: updated.version }));
      router.navigate(noteHref(props.note.id));
    },
  });
  const deleteNoteMut = useEndpointMutation("note.delete", { awaitInvalidation: false });
  const busy = computed(
    () =>
      writeDocMut.pending() ||
      appendBlockMut.pending() ||
      createIssueMut.pending() ||
      updateNoteMut.pending() ||
      saveVersionMut.pending() ||
      deleteNoteMut.pending(),
  );

  const effectiveVersion = computed((): number | undefined => {
    const v = props.versionParam;
    return v !== undefined && v > 0 && v < props.note.version ? v : undefined;
  });
  const historyPreview = signal<NoteHistoryPreviewResult | undefined>(undefined);
  const renamingTitle = signal(false);
  const titleDraft = signal("");
  const isHistorical = computed(() => effectiveVersion() !== undefined);
  const readOnlyMode = computed(() => isHistorical() || historyPreview() !== undefined);
  const displayVersion = computed(() => effectiveVersion() ?? props.note.version);
  const historicalBannerText = computed(() => {
    const snap = historyPreview();
    if (snap !== undefined) {
      return t("web.note.timeline.previewBanner", { summary: snap.entry?.summary ?? snap.frontiers.slice(0, 8) });
    }
    const v = effectiveVersion();
    if (v === undefined) return "";
    const meta = props.note.versions.find((item) => item.version === v);
    const note = meta?.note ? ` — ${meta.note}` : "";
    return t("web.note.timeline.versionBanner", { version: v, note });
  });
  const previewDocView = computed((): DocView | undefined => {
    const snap = historyPreview();
    if (!snap || props.note.noteType !== "doc") return undefined;
    const docFile = snap.files.find((f) => f.path === "structure/doc.json");
    if (!docFile) return undefined;
    const res = parseJsonSafe(docFile.content);
    if (!res.ok) return undefined;
    const parsed = res.value;
    if (typeof parsed !== "object" || parsed === null || !("blocks" in parsed)) return undefined;
    const checked = z.array(DocBlockSchema).safeParse(parsed.blocks);
    if (!checked.success) return undefined;
    return {
      noteId: props.note.id,
      title: props.note.title,
      blocks: checked.data,
      wordCount: 0,
      slideCount: 0,
      extractedLinks: [],
    };
  });
  const startHeaderRename = () => {
    if (readOnlyMode() || busy()) return;
    titleDraft.set(props.note.title);
    renamingTitle.set(true);
  };
  const commitHeaderRename = () => {
    const next = untracked(titleDraft).trim();
    renamingTitle.set(false);
    if (next && next !== props.note.title) {
      void updateNoteMut.mutate({ id: props.note.id, title: next });
    }
  };

  const installedApplet = useInstalledNoteApplet(() => props.note.id);
  const suggestions = useNoteSuggestions(() => props.note.id);
  const presence = useNotePresence(() => props.note.id, { enabled: () => !isHistorical() });
  // Your own open suggestions are edits not yet in the doc; the header says so, not only each block card.
  const suggestingOwnEdits = computed(() => !isHistorical() && suggestions.open().some((s) => isOwnSuggestionAuthor(s.author)));
  // Docs review suggestions inline on each block; the strip is for note types without inline cards. No Tab/Esc shortcuts: a habitual key must not resolve someone else's suggestion.
  const topSuggestion = computed((): Suggestion | undefined => (!isHistorical() && props.note.noteType !== "doc" ? suggestions.open()[0] : undefined));

  useReportViewContext(
    () => props.note.id,
    () => ({
      noteType: props.note.noteType,
      title: props.note.title,
      activeTab: showFiles() ? "files" : "preview",
      ...(displayVersion() > 0 ? { version: displayVersion() } : {}),
    }),
  );

  const docView = useQuery(() => noteDocQuery(props.note.id), {
    enabled: () => props.note.noteType === "doc",
  });
  effect(() => {
    const id = props.note.id;
    if (props.note.noteType !== "doc" || isHistorical()) return;
    return followNote(noteId(String(id)), 0, (ev) => {
      if (ev._tag === "Reset" || ev.files.some((f) => f.path === "structure/doc.json")) {
        void queries.invalidateTags([resourceTag.noteDoc(id), resourceTag.noteLinks("note", id)]);
      }
    });
  });
  const links = useQuery(() => noteLinksQuery(props.note.id));
  const baseSnap = useQuery(() => noteBaseQuery({ id: props.note.id, sheetId: activeSheetId(), viewId: activeViewId(), query: baseQuery() }), {
    enabled: () => props.note.noteType === "base",
    keepPrevious: true,
  });
  const currentBaseSnap = computed(() => ready(baseSnap, undefined) ?? baseSnap.previous()?.value);
  const baseError = computed(() => (baseSnap.error() !== undefined ? reasonOf(baseSnap.error()) : undefined));

  const issuesList = computed(() => board()?.issues ?? []);
  const pinned = computed(() => isPinned(`note:${props.note.id}`));
  const breadcrumbs = computed((): readonly Note[] => {
    const byId = new Map(props.notes.map((n) => [String(n.id), n]));
    const chain: Note[] = [];
    const seen = new Set<string>([props.note.id]);
    let curId = props.note.parentId;
    while (curId !== undefined && !seen.has(curId)) {
      seen.add(curId);
      const parent = byId.get(curId);
      if (!parent) break;
      chain.unshift(parent);
      curId = parent.parentId;
    }
    return chain;
  });

  const saveDoc = async (doc: { readonly version: number; readonly blocks: readonly DocBlock[] }) => {
    const payload = encodeJsonFile(doc);
    await writeDocMut.mutate({
      id: props.note.id,
      files: [{ path: "structure/doc.json", content: payload, mime: "application/json" }],
      summary: "Edit document",
    });
  };

  const appendBlock = async (block: DocBlock, afterBlockId?: string) => {
    await appendBlockMut.mutate({
      id: props.note.id,
      block,
      ...(afterBlockId !== undefined ? { afterBlockId } : {}),
    });
  };

  const createIssueFromBlock = async (title: string): Promise<IssueId | undefined> => {
    const made = await createIssueMut.mutate({
      title,
      description: `${kindLabel(props.note)} · ${noteHref(props.note.id)}`,
      requestKey: newSendKey(),
    });
    return made?.id;
  };

  const baseActions = createBaseHostActions({
    note: () => props.note,
    activeSheetId,
    queries,
    toast,
  });

  const saveVersion = () => {
    void saveVersionMut.mutate({ id: props.note.id });
  };

  const createLinkedIssue = () => {
    void (async () => {
      const made = await createIssueMut.mutate({
        title: props.note.title,
        description: `${kindLabel(props.note)} · ${noteHref(props.note.id)}`,
        ...(props.note.noteType === "doc" ? { bodyNoteId: props.note.id } : {}),
        requestKey: newSendKey(),
      });
      if (made !== undefined && props.note.noteType !== "doc") {
        await updateNoteMut.mutate({ id: props.note.id, issue: made.id });
      }
    })();
  };

  const confirmDelete = () => {
    const title = props.note.title;
    void deleteNoteMut.mutateAsync({ id: props.note.id }).then(
      () => {
        deleteOpen.set(false);
        toast(t("web.note.page.deleted", { title }));
        router.navigate("/library");
      },
      (err) => {
        toast(reasonOf(err), "bad");
      },
    );
  };

  const openStandaloneApplet = () => {
    const applet = currentHost().applet;
    const info = installedApplet();
    if (!applet || !info) return;
    void applet.open(props.note.id).then(
      () => toast(t("web.note.applet.openedToast", { name: info.appName })),
      (e) => toast(reasonOf(e), "bad"),
    );
  };

  return (
    <View class={props.note.noteType === "canvas" && !showFiles() ? "h-full min-h-0 min-w-0 flex-1 bg-transparent" : "h-full min-h-0 min-w-0 flex-1 bg-page"}>
      <PageHeader
        testid="note-header"
        class="bg-page"
        right={
          <>
            <View testID="note-version-badge" class="h-6 shrink-0 items-center justify-center rounded-sm px-1.5">
              <Text class="text-2xs font-medium text-faint tabular-nums">
                {displayVersion() > 0 ? t("web.note.card.version", { version: displayVersion() }) : t("web.note.page.liveVersion")}
              </Text>
            </View>
            <If when={isHistorical()}>
              <Button testID="note-version-back-live" size="control" onPress={() => router.navigate(noteHref(props.note.id))}>
                {t("web.note.timeline.backToLive")}
              </Button>
            </If>

            <CollabToolbar
              note={props.note}
              peers={presence.peers()}
              suggestions={suggestions.open()}
              historyOpen={historyOpen()}
              filesOpen={showFiles()}
              onAcceptSuggestion={(sid: SuggestionId) => void suggestions.accept(sid)}
              onRejectSuggestion={(sid: SuggestionId) => void suggestions.reject(sid)}
              onToggleHistory={() => historyOpen.set(!historyOpen())}
            />

            <If when={installedApplet()}>
              {(info) => (
                <Button testID="note-open-applet" size="control" icon="play" onPress={() => openStandaloneApplet()}>
                  {info().appName}
                </Button>
              )}
            </If>

            <IconButton
              icon="chat"
              size={16}
              label={railOpen() ? t("web.note.page.railHide") : t("web.note.page.railShow")}
              testid="note-rail-toggle"
              pressed={railOpen()}
              onClick={() => railOpen.set(!railOpen())}
            />

            <Menu
              open={menuOpen()}
              onOpenChange={(e) => menuOpen.set(e.open)}
              placement="bottom"
              align="end"
              offset={4}
              popupClass={menuPopupClass}
              popupStartingClass={popupTransition("opacity-0")}
              popupEndingClass={popupTransition("opacity-0")}
              trigger={
                <View
                  role="button"
                  testID="note-more"
                  accessibilityLabel={t("web.note.page.more")}
                  tooltip={<Bubble text={t("web.note.page.more")} />}
                  class="size-7 shrink-0 items-center justify-center rounded-md hover:bg-hover aria-expanded:bg-selected"
                >
                  <Icon name="more" size={16} tone="muted" />
                </View>
              }
            >
              <MenuItem testID="note-view-mode" onSelect={() => showFiles.set(!showFiles())} class={menuRowClass}>
                <Icon name={showFiles() ? "show" : "folder"} size={14} tone="muted" />
                <Text class="min-w-0 flex-1 truncate text-sm text-ink">{showFiles() ? t("web.note.page.previewTab") : t("web.note.page.filesTab")}</Text>
              </MenuItem>
              <If when={props.note.noteType === "doc"}>
                <MenuItem
                  testID="note-open-presenter"
                  onSelect={() => router.navigate(presenterHref({ id: props.note.id, version: effectiveVersion() }))}
                  class={menuRowClass}
                >
                  <Icon name="present" size={14} tone="muted" />
                  <Text class="min-w-0 flex-1 truncate text-sm text-ink">
                    {t("web.note.doc.slidesCount", { n: ready(docView, undefined)?.slideCount ?? 0 })}
                  </Text>
                </MenuItem>
              </If>
              <MenuItem testID="note-save-version" onSelect={() => saveVersion()} class={menuRowClass}>
                <Icon name="check" size={14} tone="muted" />
                <Text class="min-w-0 flex-1 truncate text-sm text-ink">{t("web.note.edit.save")}</Text>
              </MenuItem>
              <MenuItem testID="note-pin" onSelect={() => togglePinned(`note:${props.note.id}`)} class={menuRowClass}>
                <Icon name="pin" size={14} tone={pinned() ? "wheat" : "muted"} />
                <Text class="min-w-0 flex-1 truncate text-sm text-ink">{pinned() ? t("web.library.content.unpin") : t("web.library.content.pin")}</Text>
              </MenuItem>
              <If
                when={props.note.noteType === "doc"}
                else={
                  <MenuItem
                    testID="note-export"
                    onSelect={() => void exportNoteDirectory(props.note, effectiveVersion()).catch((e) => toast(reasonOf(e), "bad"))}
                    class={menuRowClass}
                  >
                    <Icon name="download" size={14} tone="muted" />
                    <Text class="min-w-0 flex-1 truncate text-sm text-ink">{t("web.library.content.exportArtifact")}</Text>
                  </MenuItem>
                }
              >
                <MenuItem
                  testID="note-export-pdf-doc"
                  onSelect={() => void exportNotePdf(props.note, "doc", { version: effectiveVersion() }).catch((e) => toast(reasonOf(e), "bad"))}
                  class={menuRowClass}
                >
                  <Icon name="pdf" size={14} tone="muted" />
                  <Text class="min-w-0 flex-1 truncate text-sm text-ink">{t("web.note.export.pdfDoc")}</Text>
                </MenuItem>
                <MenuItem
                  testID="note-export-pdf-slides"
                  onSelect={() =>
                    void exportNotePdf(props.note, "slides", { version: effectiveVersion(), includeSpeakerNotes: true }).catch((e) => toast(reasonOf(e), "bad"))
                  }
                  class={menuRowClass}
                >
                  <Icon name="presenter" size={14} tone="muted" />
                  <Text class="min-w-0 flex-1 truncate text-sm text-ink">{t("web.note.export.pdfSlides")}</Text>
                </MenuItem>
                <MenuItem
                  testID="note-export-html"
                  onSelect={() => void exportNoteHtml(props.note, { version: effectiveVersion() }).catch((e) => toast(reasonOf(e), "bad"))}
                  class={menuRowClass}
                >
                  <Icon name="web" size={14} tone="muted" />
                  <Text class="min-w-0 flex-1 truncate text-sm text-ink">{t("web.note.export.html")}</Text>
                </MenuItem>
                <MenuItem
                  testID="note-export"
                  onSelect={() => void exportNoteDirectory(props.note, effectiveVersion()).catch((e) => toast(reasonOf(e), "bad"))}
                  class={menuRowClass}
                >
                  <Icon name="download" size={14} tone="muted" />
                  <Text class="min-w-0 flex-1 truncate text-sm text-ink">{t("web.note.export.markdown")}</Text>
                </MenuItem>
                <MenuItem
                  testID="note-export-png"
                  onSelect={() => void exportNoteLongPng(props.note).catch((e) => toast(reasonOf(e), "bad"))}
                  class={menuRowClass}
                >
                  <Icon name="image" size={14} tone="muted" />
                  <Text class="min-w-0 flex-1 truncate text-sm text-ink">{t("web.note.export.longPng")}</Text>
                </MenuItem>
              </If>
              <MenuItem testID="note-issue" onSelect={() => createLinkedIssue()} class={menuRowClass}>
                <Icon name="issues" size={14} tone="muted" />
                <Text class="min-w-0 flex-1 truncate text-sm text-ink">{t("web.library.content.turnIntoIssue")}</Text>
              </MenuItem>
              <If when={currentHost().applet !== undefined}>
                <MenuItem testID="note-manage-applet" onSelect={() => appletOpen.set(true)} class={menuRowClass}>
                  <Icon name="devices" size={14} tone="muted" />
                  <Text class="min-w-0 flex-1 truncate text-sm text-ink">
                    {installedApplet() ? t("web.note.applet.manageApp") : t("web.note.applet.button")}
                  </Text>
                </MenuItem>
              </If>
              <MenuSeparator class={menuSeparatorClass} />
              <MenuItem
                testID="note-delete"
                onSelect={() => deleteOpen.set(true)}
                class="h-7 flex-row items-center gap-2 rounded-md px-2 hover:bg-bad-soft focus:bg-bad-soft"
              >
                <Icon name="delete" size={14} tone="berry" />
                <Text class="min-w-0 flex-1 truncate text-sm text-berry">{verb("delete")}</Text>
              </MenuItem>
            </Menu>
          </>
        }
      >
        <>
          <If when={!contentSidebarOpen.get()}>
            <IconButton
              icon="sidebar"
              size={16}
              label={t("web.library.content.sidebarToggle")}
              testid="content-sidebar-toggle"
              onClick={() => contentSidebarOpen.set(true)}
            />
          </If>
          <View class="min-w-0 flex-1 flex-row items-center gap-1.5 overflow-hidden">
            <View class="size-5 shrink-0 items-center justify-center rounded-sm bg-side">
              <Icon name={noteIcon(props.note)} size={12} tone="muted" />
            </View>
            <Each of={breadcrumbs()} key={(anc) => anc.id}>
              {(anc) => (
                <>
                  <View
                    role="button"
                    testID={`note-breadcrumb-${anc().id}`}
                    onPress={() => router.navigate(noteHref(anc().id))}
                    class="min-w-0 shrink rounded-sm px-1 py-0.5 hover:bg-hover"
                  >
                    <Text class="max-w-32 truncate text-xs text-muted hover:text-ink">{anc().title}</Text>
                  </View>
                  <Text class="shrink-0 text-xs text-faint">/</Text>
                </>
              )}
            </Each>
            <If
              when={renamingTitle()}
              else={
                <View
                  role={readOnlyMode() ? undefined : "button"}
                  testID="note-title"
                  onPress={readOnlyMode() ? undefined : startHeaderRename}
                  class={`min-w-0 shrink rounded-sm px-1 py-0.5 ${readOnlyMode() ? "" : "hover:bg-hover"}`}
                >
                  <Text class="truncate text-sm font-semibold text-ink">{props.note.title}</Text>
                </View>
              }
            >
              <Input
                testID="note-title-input"
                value={titleDraft()}
                autoFocus
                onChange={(e) => titleDraft.set(e.value)}
                onSubmit={commitHeaderRename}
                onBlur={commitHeaderRename}
                onKeyDown={(e) => {
                  if (e.key === "Escape") renamingTitle.set(false);
                }}
                class="h-7 min-w-36 max-w-80 rounded-md border border-accent bg-page px-2 text-sm font-semibold text-ink"
              />
            </If>
            <If when={suggestingOwnEdits()}>
              <View
                testID="note-suggest-mode"
                focusable
                accessibilityLabel={t("web.note.page.suggestModeHint")}
                tooltip={<Bubble text={t("web.note.page.suggestModeHint")} />}
                class="shrink-0"
              >
                <Tag icon="diff" label={t("web.note.page.suggestMode")} tone="neutral" />
              </View>
            </If>
          </View>
        </>
      </PageHeader>

      <If when={readOnlyMode()}>
        <Banner tone="info" edge icon="clock" testID="note-version-banner">
          <View class="flex-row items-center justify-between gap-2">
            <Text class="min-w-0 flex-1 truncate text-xs font-medium text-muted">{historicalBannerText()}</Text>
            <Button
              size="compact"
              tone="quiet"
              testID="note-version-back-live"
              onPress={() => {
                historyPreview.set(undefined);
                if (isHistorical()) router.navigate(noteHref(props.note.id));
              }}
            >
              {t("web.note.timeline.backToLive")}
            </Button>
          </View>
        </Banner>
      </If>

      <If when={topSuggestion()}>
        {(sug) => (
          <View testID="note-inline-suggestion" class="shrink-0 flex-row items-center justify-between gap-2 border-b border-line bg-warn-soft px-3 py-1.5">
            <View class="min-w-0 flex-1 flex-row items-center gap-2">
              <Icon name="edit" size={13} tone="warn-ink" />
              <If when={suggestions.open().length > 1}>
                <Text testID="note-inline-suggestion-count" class="shrink-0 text-2xs text-warn-ink tabular-nums">{`1/${suggestions.open().length}`}</Text>
              </If>
              <Text class="shrink-0 text-xs font-semibold text-warn-ink">
                {t("web.note.suggestions.by", { name: suggestionAuthorName(sug().author, ready(agentsQuery, [])) })}
              </Text>
              <Text class="min-w-0 flex-1 truncate text-xs text-ink">
                {sug().change.summary ?? (sug().change.delete === true ? t("web.note.suggestions.delete") : (sug().change.content ?? sug().change.patch ?? ""))}
              </Text>
            </View>
            <View class="shrink-0 flex-row items-center gap-1.5">
              <Button size="compact" tone="quiet" testID="inline-suggestion-reject" onPress={() => void suggestions.reject(sug().id)}>
                {verb("dismiss")}
              </Button>
              <Button size="compact" tone="primary" testID="inline-suggestion-accept" onPress={() => void suggestions.accept(sug().id)}>
                {t("web.note.suggestions.accept")}
              </Button>
            </View>
          </View>
        )}
      </If>

      <View class="min-h-0 min-w-0 flex-1 flex-row">
        <View class="min-h-0 min-w-0 flex-1">
          <If
            when={showFiles()}
            else={
              <>
                <If when={props.note.noteType === "doc"}>
                  <BlockDocView
                    note={props.note}
                    docView={previewDocView() ?? ready(docView, undefined)}
                    notes={props.notes}
                    issues={issuesList()}
                    links={ready(links, undefined)}
                    presences={presence.peers()}
                    busy={busy()}
                    readOnly={readOnlyMode()}
                    savedAt={savedAt()}
                    onSaveDoc={readOnlyMode() ? () => undefined : saveDoc}
                    onAppendBlock={readOnlyMode() ? undefined : appendBlock}
                    onRenameTitle={readOnlyMode() ? undefined : (title: string) => updateNoteMut.mutate({ id: props.note.id, title }).then(() => undefined)}
                    onCreateIssueFromBlock={readOnlyMode() ? undefined : createIssueFromBlock}
                    onOpenNote={(nid: NoteId) => router.navigate(noteHref(nid))}
                    onOpenIssue={(iid: IssueId) => router.navigate(`/issues/${encodeURIComponent(iid)}`)}
                    onOpenPresenter={() => router.navigate(presenterHref({ id: props.note.id, version: effectiveVersion() }))}
                  />
                </If>
                <If when={props.note.noteType === "base"}>
                  <BaseView
                    note={props.note}
                    snapshot={currentBaseSnap()}
                    error={baseError()}
                    notes={props.notes}
                    issues={issuesList()}
                    activeSheetId={activeSheetId()}
                    activeViewId={activeViewId()}
                    busy={busy() || readOnlyMode()}
                    onSearch={(q: string) => baseQuery.set(q)}
                    onSelectView={(sid: string, vid: string | undefined) => {
                      activeSheetId.set(sid || undefined);
                      activeViewId.set(vid || undefined);
                    }}
                    onUpsertRow={readOnlyMode() ? () => undefined : baseActions.upsertRow}
                    onMutateColumn={readOnlyMode() ? undefined : baseActions.mutateColumn}
                    onMutateView={readOnlyMode() ? undefined : baseActions.mutateView}
                    onMutateRow={readOnlyMode() ? undefined : baseActions.mutateRow}
                    onSetRowInTree={readOnlyMode() ? undefined : baseActions.setRowInTree}
                    onRunAgentColumn={readOnlyMode() ? async () => undefined : baseActions.runAgentColumn}
                    onOpenNote={(nid: NoteId) => router.navigate(noteHref(nid))}
                    onOpenIssue={(iid: IssueId) => router.navigate(`/issues/${encodeURIComponent(iid)}`)}
                    onCreatePageForRow={readOnlyMode() ? undefined : baseActions.createPageForRow}
                  />
                </If>
                <If when={props.note.noteType === "canvas"}>
                  <CanvasView
                    note={props.note}
                    version={effectiveVersion()}
                    presence={presence}
                    onRefresh={() => void queries.invalidateTags([resourceTag.note(props.note.id), resourceTag.notes()])}
                    onOpenChat={() => railOpen.set(true)}
                  />
                </If>
                <If when={props.note.noteType === "media"}>
                  <MediaView
                    note={props.note}
                    version={effectiveVersion()}
                    onOpenIssue={(iid: IssueId) => router.navigate(`/issues/${encodeURIComponent(iid)}`)}
                  />
                </If>
              </>
            }
          >
            <NoteDirectoryView noteId={props.note.id} version={effectiveVersion()} onOpenNote={(nid: NoteId) => router.navigate(noteHref(nid))} />
          </If>
        </View>

        <HistoryPanel
          noteId={props.note.id}
          open={historyOpen()}
          selectedVersion={effectiveVersion()}
          onPickVersion={(version) => {
            historyPreview.set(undefined);
            router.navigate(noteHref(props.note.id, version));
          }}
          onPreview={(snap) => historyPreview.set(snap)}
          onForked={(forked) => {
            historyPreview.set(undefined);
            router.navigate(noteHref(forked.id));
          }}
          onChanged={() => {
            void queries.invalidateTags([...resourceTag.noteAll(props.note.id), resourceTag.notes()]);
          }}
          onClose={() => {
            historyPreview.set(undefined);
            historyOpen.set(false);
          }}
        />

        <If when={railOpen()}>
          <View testID="note-rail" accessibilityLabel={t("web.note.page.rail")} class="h-full w-84 shrink-0 border-l border-line bg-side">
            <props.chat channel={undefined} issue={undefined} point={undefined} onClose={() => railOpen.set(false)} />
          </View>
        </If>
      </View>

      <InstallAppletModal open={appletOpen()} note={props.note} onClose={() => appletOpen.set(false)} />

      <ConfirmDialog
        open={deleteOpen()}
        onClose={() => deleteOpen.set(false)}
        question={t("web.note.page.deleteAsk", { title: props.note.title })}
        consequences={[t("web.note.page.deleteDetail")]}
        confirm={verb("delete")}
        busy={busy()}
        testid="note-delete"
        onConfirm={confirmDelete}
      />
    </View>
  );
}

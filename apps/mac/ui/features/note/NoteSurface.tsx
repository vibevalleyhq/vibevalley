import { computed, signal, View } from "nsh";

import { t } from "@vibevalley/i18n";
import type { DocBlock, IssueId, Note, NoteId } from "@vibevalley/protocol";

import { toast } from "../../design/toasts";
import { newSendKey, reasonOf } from "../../infra/api";
import { encodeJsonFile } from "../../infra/base/json";
import { useBoardSlice } from "../../infra/frame";
import { ready, resourceTag, useEndpointMutation, useQuery, useQueryClient } from "../../infra/query";
import { useRouter } from "../../infra/router";
import { BlockDocView } from "./BlockDocView";
import { kindLabel, noteHref, useNotes } from "./NoteCard";
import { NoteDirectoryView } from "./NoteDirectoryView";
import { presenterHref } from "./slides";
import { createBaseHostActions, noteBaseQuery, noteDocQuery, noteLinksQuery } from "./store";
import { BaseView } from "./views/BaseView";
import { CanvasView } from "./views/CanvasView";
import { MediaView } from "./views/MediaView";

export function useNoteSurface(getNote: () => Note) {
  const queries = useQueryClient();
  const board = useBoardSlice();
  const allNotes = useNotes(() => ({}));
  const showFiles = signal(false);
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
  const renameMut = useEndpointMutation("note.update", { awaitInvalidation: false });
  const busy = computed(() => writeDocMut.pending() || appendBlockMut.pending() || createIssueMut.pending() || renameMut.pending());

  const docView = useQuery(() => noteDocQuery(getNote().id), {
    enabled: () => getNote().noteType === "doc",
  });
  const links = useQuery(() => noteLinksQuery(getNote().id), {
    enabled: () => getNote().noteType === "doc",
  });
  const baseSnap = useQuery(() => noteBaseQuery({ id: getNote().id, sheetId: activeSheetId(), viewId: activeViewId(), query: baseQuery() }), {
    enabled: () => getNote().noteType === "base",
    keepPrevious: true,
  });
  const currentBaseSnap = computed(() => ready(baseSnap, undefined) ?? baseSnap.previous()?.value);
  const baseError = computed(() => (baseSnap.error() !== undefined ? reasonOf(baseSnap.error()) : undefined));
  const notesList = computed(() => ready(allNotes, []));
  const issuesList = computed(() => board()?.issues ?? []);

  const saveDoc = async (doc: { readonly version: number; readonly blocks: readonly DocBlock[] }) => {
    await writeDocMut.mutate({
      id: getNote().id,
      files: [{ path: "structure/doc.json", content: encodeJsonFile(doc), mime: "application/json" }],
      summary: "Edit document",
    });
  };

  const appendBlock = async (block: DocBlock, afterBlockId?: string) => {
    await appendBlockMut.mutate({
      id: getNote().id,
      block,
      ...(afterBlockId !== undefined ? { afterBlockId } : {}),
    });
  };

  const renameTitle = async (title: string) => {
    await renameMut.mutate({ id: getNote().id, title });
  };

  const createIssueFromBlock = async (title: string): Promise<IssueId | undefined> => {
    const note = getNote();
    const made = await createIssueMut.mutate({
      title,
      description: `${kindLabel(note)} · ${noteHref(note.id)}`,
      requestKey: newSendKey(),
    });
    return made?.id;
  };

  const baseActions = createBaseHostActions({
    note: getNote,
    activeSheetId,
    queries,
    toast,
  });

  return {
    queries,
    showFiles,
    savedAt,
    activeSheetId,
    activeViewId,
    baseQuery,
    busy,
    docView,
    links,
    currentBaseSnap,
    baseError,
    notesList,
    issuesList,
    saveDoc,
    appendBlock,
    renameTitle,
    createIssueFromBlock,
    baseActions,
  };
}

type NoteSurfaceState = ReturnType<typeof useNoteSurface>;

export function NoteSurfaceContent(props: { readonly note: Note; readonly version: number | undefined; readonly surface: NoteSurfaceState }) {
  const router = useRouter();
  return (
    <View class="min-h-0 min-w-0 flex-1">
      <If
        when={props.surface.showFiles()}
        else={
          <>
            <If when={props.note.noteType === "doc"}>
              <BlockDocView
                note={props.note}
                docView={ready(props.surface.docView, undefined)}
                notes={props.surface.notesList()}
                issues={props.surface.issuesList()}
                links={ready(props.surface.links, undefined)}
                busy={props.surface.busy()}
                savedAt={props.surface.savedAt()}
                onSaveDoc={props.surface.saveDoc}
                onAppendBlock={props.surface.appendBlock}
                onRenameTitle={props.surface.renameTitle}
                onCreateIssueFromBlock={props.surface.createIssueFromBlock}
                onOpenNote={(nid: NoteId) => router.navigate(noteHref(nid))}
                onOpenIssue={(iid: IssueId) => router.navigate(`/issues/${encodeURIComponent(iid)}`)}
                onOpenPresenter={() => router.navigate(presenterHref({ id: props.note.id, version: props.version }))}
              />
            </If>
            <If when={props.note.noteType === "base"}>
              <BaseView
                note={props.note}
                snapshot={props.surface.currentBaseSnap()}
                error={props.surface.baseError()}
                notes={props.surface.notesList()}
                issues={props.surface.issuesList()}
                activeSheetId={props.surface.activeSheetId()}
                activeViewId={props.surface.activeViewId()}
                busy={props.surface.busy()}
                onSearch={(q: string) => props.surface.baseQuery.set(q)}
                onSelectView={(sid: string, vid: string | undefined) => {
                  props.surface.activeSheetId.set(sid || undefined);
                  props.surface.activeViewId.set(vid || undefined);
                }}
                onUpsertRow={props.surface.baseActions.upsertRow}
                onMutateColumn={props.surface.baseActions.mutateColumn}
                onMutateView={props.surface.baseActions.mutateView}
                onMutateRow={props.surface.baseActions.mutateRow}
                onSetRowInTree={props.surface.baseActions.setRowInTree}
                onRunAgentColumn={props.surface.baseActions.runAgentColumn}
                onOpenNote={(nid: NoteId) => router.navigate(noteHref(nid))}
                onOpenIssue={(iid: IssueId) => router.navigate(`/issues/${encodeURIComponent(iid)}`)}
                onCreatePageForRow={props.surface.baseActions.createPageForRow}
              />
            </If>
            <If when={props.note.noteType === "canvas"}>
              <CanvasView
                note={props.note}
                onRefresh={() => void props.surface.queries.invalidateTags([resourceTag.note(props.note.id), resourceTag.notes()])}
              />
            </If>
            <If when={props.note.noteType === "media"}>
              <MediaView note={props.note} onOpenIssue={(iid: IssueId) => router.navigate(`/issues/${encodeURIComponent(iid)}`)} />
            </If>
          </>
        }
      >
        <NoteDirectoryView noteId={props.note.id} onOpenNote={(nid: NoteId) => router.navigate(noteHref(nid))} />
      </If>
    </View>
  );
}

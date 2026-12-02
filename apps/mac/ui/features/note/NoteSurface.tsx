import { computed, signal, View } from "nsh";

import { t } from "@vibevalley/i18n";
import type { DocBlock, IssueId, Note, NoteId } from "@vibevalley/protocol";

import { toast } from "../../design/toasts";
import { createAction } from "../../infra/action";
import { api, newSendKey, reasonOf } from "../../infra/api";
import { useBoardSlice } from "../../infra/frame";
import { ready, useQuery, useQueryClient } from "../../infra/query";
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
  const act = createAction({ toastError: true });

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
    const id = getNote().id;
    await act.run(async (abortSignal) => {
      await api.note.file.write(
        {
          id,
          files: [{ path: "structure/doc.json", content: `${JSON.stringify(doc, null, 2)}\n`, mime: "application/json" }],
          summary: "Edit document",
        },
        { signal: abortSignal },
      );
      savedAt.set(Date.now());
      void queries.invalidate({ prefix: ["note-doc", id] });
      void queries.invalidate({ prefix: ["note-links", "note", id] });
    });
  };

  const appendBlock = async (block: DocBlock, afterBlockId?: string) => {
    const id = getNote().id;
    await act.run(async (abortSignal) => {
      await api.note.doc.appendBlock(
        {
          id,
          block,
          ...(afterBlockId !== undefined ? { afterBlockId } : {}),
        },
        { signal: abortSignal },
      );
      savedAt.set(Date.now());
      void queries.invalidate({ prefix: ["note-doc", id] });
    });
  };

  const createIssueFromBlock = async (title: string): Promise<IssueId | undefined> => {
    const note = getNote();
    return act.run(async (abortSignal) => {
      const made = await api.issue.create(
        {
          title,
          description: `${kindLabel(note)} · ${noteHref(note.id)}`,
          requestKey: newSendKey(),
        },
        { signal: abortSignal },
      );
      toast(t("web.library.content.issueCreated"));
      return made.id;
    });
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
    busy: act.pending,
    docView,
    links,
    currentBaseSnap,
    baseError,
    notesList,
    issuesList,
    saveDoc,
    appendBlock,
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
                onRenameTitle={(title: string) =>
                  api.note.update({ id: props.note.id, title }).then(() => void props.surface.queries.invalidate({ prefix: ["notes"] }))
                }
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
              <CanvasView note={props.note} onRefresh={() => void props.surface.queries.invalidate({ prefix: ["notes"] })} />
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

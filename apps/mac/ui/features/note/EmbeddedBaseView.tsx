import { computed, effect, signal } from "nsh";

import type { IssueId, NoteId } from "@vibevalley/protocol";

import { Region } from "../../design/layout";
import { SkeletonLines } from "../../design/Skeleton";
import { toast } from "../../design/toasts";
import { reasonOf } from "../../infra/api";
import { useBoardSlice } from "../../infra/frame";
import { followNote } from "../../infra/gateway";
import { ready, resourceTag, useQuery, useQueryClient } from "../../infra/query";
import { useRouter } from "../../infra/router";
import { noteHref, useNote, useNotes } from "./NoteCard";
import { createBaseHostActions, noteBaseQuery } from "./store";
import { BaseView } from "./views/BaseView";
import { CompareReviewer } from "./views/CompareReviewer";

/** A Base drawn in full inside another page (an issue's acceptance table): its views, cells and rows stay editable. */
export function EmbeddedBaseView(props: { readonly noteId: NoteId; readonly viewId?: string | undefined; readonly testid?: string | undefined }) {
  const router = useRouter();
  const queries = useQueryClient();
  const board = useBoardSlice();
  const noteRes = useNote(() => props.noteId);
  const notes = useNotes(() => ({}));
  const activeSheetId = signal<string | undefined>(undefined);
  const activeViewId = signal<string | undefined>(undefined);
  const search = signal("");
  const snap = useQuery(() => noteBaseQuery({ id: props.noteId, sheetId: activeSheetId(), viewId: activeViewId() ?? props.viewId, query: search() }), {
    keepPrevious: true,
  });
  const current = computed(() => ready(snap, undefined) ?? snap.previous()?.value);
  const error = computed(() => (snap.error() !== undefined ? reasonOf(snap.error()) : undefined));
  const note = computed(() => ready(noteRes, undefined));
  // A Base scrolls its own rows, so inside a page that scrolls it gets a height sized to its rows, up to a screenful.
  const height = computed(() => Math.max(220, Math.min(560, 136 + (current()?.totalRows ?? 0) * 40)));

  effect(() => {
    const id = props.noteId;
    return followNote(id, 0, (ev) => {
      if (ev._tag === "Reset" || ev.files.some((f) => f.path === "structure/base.json")) void queries.invalidateTags([resourceTag.noteBase(id)]);
    });
  });

  return (
    <Region testID={props.testid} class="min-w-0" style={{ height: height() }}>
      <If when={note()} else={<SkeletonLines rows={["92%", "70%", "84%"]} gap="sm" />}>
        {(n) => {
          const actions = createBaseHostActions({ note: n, activeSheetId, queries, toast: (msg) => toast(msg) });
          return (
            <BaseView
              note={n()}
              snapshot={current()}
              error={error()}
              notes={ready(notes, [])}
              issues={board()?.issues ?? []}
              activeSheetId={activeSheetId()}
              activeViewId={activeViewId() ?? props.viewId}
              onSearch={(q: string) => search.set(q)}
              onSelectView={(sid: string, vid: string | undefined) => {
                activeSheetId.set(sid || undefined);
                activeViewId.set(vid || undefined);
              }}
              onUpsertRow={actions.upsertRow}
              onMutateColumn={actions.mutateColumn}
              onMutateView={actions.mutateView}
              onMutateRow={actions.mutateRow}
              onSetRowInTree={actions.setRowInTree}
              onRunAgentColumn={actions.runAgentColumn}
              onOpenNote={(nid: NoteId) => router.navigate(noteHref(nid))}
              onOpenIssue={(iid: IssueId) => router.navigate(`/issues/${encodeURIComponent(iid)}`)}
              onCreatePageForRow={actions.createPageForRow}
            />
          );
        }}
      </If>
    </Region>
  );
}

/** The compare reviewer over a Base's rows from the first still pending, writing as the user (an acceptance table's 走查). */
export function AcceptanceReviewer(props: { readonly noteId: NoteId; readonly open: boolean; readonly onClose: () => void }) {
  const queries = useQueryClient();
  const noteRes = useNote(() => props.noteId);
  const snap = useQuery(() => noteBaseQuery({ id: props.noteId, sheetId: undefined, viewId: "v_table", query: "" }), { enabled: () => props.open });
  const current = computed(() => ready(snap, undefined));
  const note = computed(() => ready(noteRes, undefined));
  const write = (run: () => Promise<void>) => void run().catch((e: Error) => toast(reasonOf(e), "bad"));
  return (
    <If when={note()}>
      {(n) => {
        const actions = createBaseHostActions({ note: n, activeSheetId: () => undefined, queries, toast: (msg) => toast(msg) });
        return (
          <CompareReviewer
            open={props.open && current() !== undefined}
            rows={current()?.rows ?? []}
            columns={current()?.columns ?? []}
            noteId={props.noteId}
            writes={{
              setCells: (rowId, cells) => write(() => actions.upsertRow({ id: props.noteId, rowId, cells: { ...cells }, origin: "user" })),
              addRow: (cells, rowId) => write(() => actions.upsertRow({ id: props.noteId, ...(rowId ? { rowId } : {}), cells: { ...cells }, origin: "user" })),
            }}
            onClose={props.onClose}
          />
        );
      }}
    </If>
  );
}

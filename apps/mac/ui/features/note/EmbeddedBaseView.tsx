import { computed, effect, signal, View } from "nsh";

import type { IssueId, NoteId } from "@vibevalley/protocol";

import { SkeletonLines } from "../../design/Skeleton";
import { toast } from "../../design/toasts";
import { reasonOf } from "../../infra/api";
import { useBoardSlice } from "../../infra/frame";
import { followNote } from "../../infra/gateway";
import { ready, useQuery, useQueryClient } from "../../infra/query";
import { useRouter } from "../../infra/router";
import { noteHref, useNote, useNotes } from "./NoteCard";
import { createBaseHostActions, noteBaseQuery } from "./store";
import { BaseView } from "./views/BaseView";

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
      if (ev._tag === "Reset" || ev.files.some((f) => f.path === "structure/base.json")) void queries.invalidate({ prefix: ["note-base", id] });
    });
  });

  return (
    <View testID={props.testid} class="min-w-0" style={{ height: height() }}>
      <If when={note()} else={<SkeletonLines rows={["92%", "70%", "84%"]} gap="sm" />}>
        {(n) => {
          const actions = createBaseHostActions({ note: n, activeSheetId, queries, toast: (msg) => toast(msg) });
          const guarded =
            <T,>(run: (req: T) => Promise<void>) =>
            (req: T): Promise<void> =>
              run(req).catch((e: Error) => void toast(reasonOf(e), "bad"));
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
              onUpsertRow={guarded(actions.upsertRow)}
              onMutateColumn={guarded(actions.mutateColumn)}
              onMutateView={guarded(actions.mutateView)}
              onMutateRow={guarded(actions.mutateRow)}
              onSetRowInTree={actions.setRowInTree}
              onRunAgentColumn={actions.runAgentColumn}
              onOpenNote={(nid: NoteId) => router.navigate(noteHref(nid))}
              onOpenIssue={(iid: IssueId) => router.navigate(`/issues/${encodeURIComponent(iid)}`)}
              onCreatePageForRow={actions.createPageForRow}
            />
          );
        }}
      </If>
    </View>
  );
}

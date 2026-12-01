import { computed, effect, signal, Text, View } from "nsh";

import { t } from "@vibevalley/i18n";
import type { DocBlock, Issue, IssueId, Note, NoteId, Suggestion, SuggestionId } from "@vibevalley/protocol";
import { issueId, noteId } from "@vibevalley/protocol/schema";

import { Button } from "../../design/Button";
import { Icon } from "../../design/Icon";
import { Markdown } from "../../design/Markdown";
import { SkeletonLines } from "../../design/Skeleton";
import { toast } from "../../design/toasts";
import { verb } from "../../design/verbs";
import { createAct } from "../../infra/act";
import { api } from "../../infra/api";
import { useBoardSlice } from "../../infra/frame";
import { followNote } from "../../infra/gateway";
import { ready, useAgents, useQuery, useQueryClient } from "../../infra/query";
import { useRouter } from "../../infra/router";
import { BlockDocView } from "./BlockDocView";
import { type HostedBase, HostedBaseContext } from "./doc/baseEmbedHost";
import { noteHref, useNote, useNotes } from "./NoteCard";
import { resolveDescriptionNoteLinks } from "./NoteLinkPills";
import { noteDocQuery, noteLinksQuery, useNoteSuggestions } from "./store";
import { suggestionAuthorName } from "./suggestionAuthor";

interface IssueBodyEditorProps {
  readonly issue: Issue;
  readonly editable?: boolean | undefined;
  readonly description?: string | undefined;
  readonly notes?: readonly Note[] | undefined;
  readonly onDraftDescription?: ((next: string) => void) | undefined;
  readonly onOpenNote?: ((id: NoteId) => void) | undefined;
  readonly onOpenIssue?: ((id: IssueId) => void) | undefined;
  readonly sectionTitle?: string | undefined;
  readonly emptyLabel?: string | undefined;
  readonly placeholder?: string | undefined;
  readonly testid?: string | undefined;
  readonly bordered?: boolean | undefined;
  readonly onBodyNoteHref?: ((href: string | undefined) => void) | undefined;
  /** An embedded Base of the body drawn in place of the doc's own embed, such as the issue's acceptance table. */
  readonly hostedBase?: HostedBase | undefined;
}

function MaterializedIssueBody(props: {
  readonly noteId: NoteId;
  readonly issue: Issue;
  readonly notes: readonly Note[];
  readonly issues: readonly Issue[];
  readonly fallbackDescription: string;
  readonly sectionTitle: string;
  readonly autoFocusTrigger?: number | undefined;
  readonly onBodyNoteHref?: ((href: string | undefined) => void) | undefined;
  readonly onOpenNote: (id: NoteId) => void;
  readonly onOpenIssue: (id: IssueId) => void;
}) {
  const agentsQuery = useAgents();
  const queries = useQueryClient();
  const act = createAct((msg) => toast(msg, "bad"));
  const savedAt = signal<number | undefined>(undefined);

  effect(() => {
    props.onBodyNoteHref?.(noteHref(props.noteId));
    return () => props.onBodyNoteHref?.(undefined);
  });

  const noteRes = useNote(() => props.noteId);
  const docQuery = useQuery(() => noteDocQuery(props.noteId));
  const linksQuery = useQuery(() => noteLinksQuery(props.noteId));
  const suggestions = useNoteSuggestions(() => props.noteId);

  const loadedNote = computed(() => ready(noteRes, undefined));
  const topSuggestion = computed((): Suggestion | undefined => suggestions.open()[0]);

  effect(() => {
    const nid = String(props.noteId);
    const stop = followNote(noteId(nid), 0, (ev) => {
      if (ev._tag === "Reset" || ev.files.some((f) => f.path === "structure/doc.json")) {
        void queries.invalidate({ prefix: ["note-doc", props.noteId] });
        void queries.invalidate({ prefix: ["note-links", "note", props.noteId] });
      }
    });
    return stop;
  });

  const saveDoc = async (doc: { readonly version: number; readonly blocks: readonly DocBlock[] }) => {
    await act.run(async () => {
      const payload = `${JSON.stringify(doc, null, 2)}\n`;
      await api.note.file.write({
        id: props.noteId,
        files: [{ path: "structure/doc.json", content: payload, mime: "application/json" }],
        summary: "Edit issue body",
      });
      savedAt.set(Date.now());
      void queries.invalidate({ prefix: ["note-doc", props.noteId] });
      void queries.invalidate({ prefix: ["note-links", "note", props.noteId] });
    });
  };

  const appendBlock = async (block: DocBlock, afterBlockId?: string) => {
    await act.run(async () => {
      await api.note.doc.appendBlock({
        id: props.noteId,
        block,
        ...(afterBlockId !== undefined ? { afterBlockId } : {}),
      });
      savedAt.set(Date.now());
      void queries.invalidate({ prefix: ["note-doc", props.noteId] });
    });
  };

  const acceptSuggestion = async (sid: SuggestionId) => {
    await act.run(async () => {
      await suggestions.accept(sid);
      void queries.invalidate({ prefix: ["note-doc", props.noteId] });
      void queries.invalidate({ prefix: ["note-links", "note", props.noteId] });
    });
  };

  return (
    <View testID="issue-body-collaborative" class="w-full min-w-0 gap-1.5">
      <Text class="text-xs font-semibold text-muted">{props.sectionTitle}</Text>

      <If when={topSuggestion()}>
        {(sug) => (
          <View testID="issue-body-suggestion" class="mb-1 flex-row items-center justify-between gap-2 rounded-lg border border-line bg-warn-soft px-3 py-1.5">
            <View class="min-w-0 flex-1 flex-row items-center gap-2">
              <Icon name="edit" size={13} tone="warn-ink" />
              <Text class="shrink-0 text-xs font-semibold text-warn-ink">
                {t("web.note.suggestions.by", { name: suggestionAuthorName(sug().author, ready(agentsQuery, [])) })}
              </Text>
              <Text class="min-w-0 flex-1 truncate text-xs text-ink">
                {sug().change.summary ?? (sug().change.delete === true ? t("web.note.suggestions.delete") : (sug().change.content ?? sug().change.patch ?? ""))}
              </Text>
            </View>
            <View class="shrink-0 flex-row items-center gap-1.5">
              <Button size="compact" tone="quiet" testID="issue-body-suggestion-reject" onPress={() => void suggestions.reject(sug().id)}>
                {verb("dismiss")}
              </Button>
              <Button size="compact" tone="primary" testID="issue-body-suggestion-accept" onPress={() => void acceptSuggestion(sug().id)}>
                {t("web.note.suggestions.accept")}
              </Button>
            </View>
          </View>
        )}
      </If>

      <If
        when={loadedNote()}
        else={
          <If when={noteRes.error() !== undefined && props.fallbackDescription !== ""} else={<SkeletonLines rows={["88%", "64%"]} gap="sm" />}>
            <View testID="issue-description-preview">
              <Markdown size="sm" text={props.fallbackDescription} />
            </View>
          </If>
        }
      >
        {(note) => (
          <BlockDocView
            embedded
            autoFocusTrigger={props.autoFocusTrigger}
            note={note()}
            docView={ready(docQuery, undefined)}
            notes={props.notes}
            issues={props.issues}
            links={ready(linksQuery, undefined)}
            busy={act.busy()}
            savedAt={savedAt()}
            onSaveDoc={saveDoc}
            onAppendBlock={appendBlock}
            onOpenNote={props.onOpenNote}
            onOpenIssue={props.onOpenIssue}
          />
        )}
      </If>
    </View>
  );
}

/**
 * Shared collaborative Issue Body surface backed directly by a 24-block Doc note (`issue.bodyNoteId`).
 * Renders embedded Loro co-editing with reviewable agent suggestions.
 */
export function IssueBodyEditor(props: IssueBodyEditorProps) {
  const router = useRouter();
  const board = useBoardSlice();

  const ownNotes = useNotes(() => ({}));
  const allNotes = computed(() => props.notes ?? ready(ownNotes, []));
  const allIssues = computed(() => board()?.issues ?? []);

  const rawDescription = computed(() => props.description ?? props.issue.description);
  const resolved = computed(() => resolveDescriptionNoteLinks(rawDescription(), allNotes()));
  const sectionTitle = computed(() => props.sectionTitle ?? t("web.issue.todo.description"));

  const openNote = (id: NoteId) => {
    if (props.onOpenNote) props.onOpenNote(id);
    else router.navigate(noteHref(id));
  };
  const openIssue = (id: IssueId) => {
    if (props.onOpenIssue) props.onOpenIssue(id);
    else router.navigate(`/issues/${id}`);
  };

  return (
    <View testID={props.testid} class={`w-full min-w-0 ${props.bordered === true ? "mt-5 border-t border-line pt-5" : ""}`}>
      <HostedBaseContext.Provider value={props.hostedBase}>
        <MaterializedIssueBody
          noteId={props.issue.bodyNoteId}
          issue={props.issue}
          notes={allNotes()}
          issues={allIssues()}
          fallbackDescription={resolved().markdown}
          sectionTitle={sectionTitle()}
          autoFocusTrigger={0}
          onBodyNoteHref={props.onBodyNoteHref}
          onOpenNote={openNote}
          onOpenIssue={(id) => openIssue(issueId(id))}
        />
      </HostedBaseContext.Provider>
    </View>
  );
}

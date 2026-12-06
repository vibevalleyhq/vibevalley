import { Clipboard, Text, View } from "nsh";
import { MenuItem, MenuSeparator } from "nsh/base";

import { t } from "@vibevalley/i18n";
import { type Note, type NoteCard as NoteCardData, type NoteListRequest, type NoteType } from "@vibevalley/protocol";
import { noteId } from "@vibevalley/protocol/schema";

import { Icon } from "../../design/Icon";
import type { IconName } from "../../design/icons";
import { ContextMenu } from "../../design/Menu";
import { toast } from "../../design/toasts";
import { defineEndpointQuery, endpointQuery, retryRead, useQuery } from "../../infra/query";
import { Link as A, useRouter } from "../../infra/router";

const fresh = 30_000;

const noteQuery = endpointQuery("note.get");
const notesQuery = defineEndpointQuery("note.list", retryRead);
export const useNote = (id: () => string) => useQuery(() => noteQuery({ id: noteId(id()) }), { interval: () => fresh });
export const useNotes = (q: () => NoteListRequest) => useQuery(() => notesQuery(q()), { interval: () => fresh });

import { noteTypeLabel } from "../../infra/state/contentNav";

export { noteTypeLabel };

/** Where a note is looked at; a version other than the latest is in the query string. */
export const noteHref = (id: string, version?: number) => `/notes/${id}${version != null && version !== 0 ? `?v=${version}` : ""}`;

export const noteTypeIcon: Record<NoteType, IconName> = {
  doc: "notes",
  base: "catalog",
  canvas: "idea",
  media: "video",
};

export const kindLabel = (n: { readonly noteType: NoteType }): string => noteTypeLabel(n.noteType);

export const noteIcon = (n: { readonly noteType: NoteType }): IconName => noteTypeIcon[n.noteType];

const cardLine = (card: NoteCardData) =>
  [...(card.version > 0 ? [t("web.note.card.version", { version: card.version })] : [t("web.note.page.liveVersion")]), ...(card.note ? [card.note] : [])].join(
    " · ",
  );

function normalizeCard(input: NoteCardData | Note): NoteCardData {
  if ("note" in input) return input;
  return {
    id: input.id,
    title: input.title,
    noteType: input.noteType,
    version: input.version,
    note: input.versions.at(-1)?.note ?? "",
  };
}

/** The card a message or issue announces a note with: the whole card opens that note or version. */
export function NoteCard(props: { readonly card?: NoteCardData | undefined; readonly note?: NoteCardData | Note | undefined }) {
  const router = useRouter();
  const resolved = (): NoteCardData | undefined => {
    const raw = props.card ?? props.note;
    return raw ? normalizeCard(raw) : undefined;
  };
  // In a chat the card opens the note beside the talk; anywhere else it goes to the note's page.
  const href = () => {
    const c = resolved();
    if (!c) return "/notes";
    const [path = ""] = router.path().split("?");
    if (!path.startsWith("/chat")) return noteHref(c.id, c.version > 0 ? c.version : undefined);
    const params = new URLSearchParams(router.path().split("?")[1] ?? "");
    params.set("note", c.id);
    return `${path}?${params.toString()}`;
  };
  return (
    <If when={resolved()}>
      {(c) => (
        <ContextMenu
          popupClass="min-w-44 rounded-lg border border-line bg-elevated p-1 shadow-float"
          trigger={
            <A
              href={href()}
              testID="note-card"
              accessibilityLabel={t("web.note.card.open", { title: c().title })}
              class="group mt-1 w-full max-w-md flex-row items-center gap-3 rounded-lg border border-line bg-page px-3 py-2.5 hover:border-faint hover:bg-hover focus-visible:outline-2 focus-visible:outline-focus"
            >
              <View class="size-9 shrink-0 items-center justify-center rounded-md bg-side">
                <Icon name={noteIcon(c())} size={20} tone="muted" />
              </View>
              <View class="min-w-0 flex-1 gap-0.5">
                <View class="flex-row items-center gap-1.5">
                  <Text class="min-w-0 flex-1 truncate text-sm font-semibold text-ink">{c().title}</Text>
                  <View class="shrink-0 rounded-xs bg-hover px-1.5 py-px">
                    <Text class="text-2xs font-medium text-muted">{kindLabel(c())}</Text>
                  </View>
                </View>
                <Text class="truncate text-xs text-muted tabular-nums">{cardLine(c())}</Text>
              </View>
              <Icon name="next" size={12} tone="faint" />
            </A>
          }
        >
          <MenuItem
            testID="note-card-menu-open"
            onSelect={() => router.navigate(noteHref(c().id, c().version > 0 ? c().version : undefined))}
            class="h-7 flex-row items-center gap-2 rounded-md px-2 hover:bg-hover"
          >
            <Icon name="open" size={12} tone="muted" />
            <Text class="text-xs text-ink">{t("web.note.canvas.openPage")}</Text>
          </MenuItem>
          <MenuItem
            testID="note-card-menu-chat"
            onSelect={() => router.navigate(`/chat?note=${encodeURIComponent(c().id)}`)}
            class="h-7 flex-row items-center gap-2 rounded-md px-2 hover:bg-hover"
          >
            <Icon name="chat" size={12} tone="muted" />
            <Text class="text-xs text-ink">{t("web.farm.helper.openChat")}</Text>
          </MenuItem>
          <MenuSeparator class="my-1 h-px bg-line" />
          <MenuItem
            testID="note-card-menu-copy"
            onSelect={() => {
              const link = `[[${c().title}]]`;
              void Clipboard.writeText(link);
              toast(link);
            }}
            class="h-7 flex-row items-center gap-2 rounded-md px-2 hover:bg-hover"
          >
            <Icon name="copy" size={12} tone="muted" />
            <Text class="text-xs text-ink">{t("web.base.rich.copy")}</Text>
          </MenuItem>
        </ContextMenu>
      )}
    </If>
  );
}

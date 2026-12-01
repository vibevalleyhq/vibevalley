import { Text, View } from "nsh";

import type { Note as NoteDoc, NoteId, NoteType } from "@vibevalley/protocol";
import { noteId as toNoteId } from "@vibevalley/protocol/schema";

import { Icon } from "../../design/Icon";
import { wikilinkSegments } from "../../infra/rich";
import { Link as A } from "../../infra/router";
import { noteHref, noteTypeIcon } from "./NoteCard";

interface ResolvedNoteLink {
  readonly id: NoteId;
  readonly label: string;
  readonly noteType?: NoteType | undefined;
}

/** Rewrites `[[note:<id>]]` wikilinks outside code blocks into `/notes/<id>` Markdown links and collects unique targets. */
export function resolveDescriptionNoteLinks(
  text: string,
  notes: readonly NoteDoc[],
): { readonly markdown: string; readonly links: readonly ResolvedNoteLink[] } {
  if (!text.includes("[[note:")) return { markdown: text, links: [] };
  const notesById = new Map(notes.map((n) => [n.id, n]));
  const seen = new Map<string, ResolvedNoteLink>();
  const markdown = wikilinkSegments(text)
    .map((seg) => {
      if (seg.kind === "text") return seg.text;
      if (seg.link?.kind !== "note") return seg.raw;
      const id = toNoteId(seg.link.id);
      const target = notesById.get(id);
      const label = seg.alias || target?.title || seg.link.id;
      if (!seen.has(id)) {
        seen.set(id, { id, label, ...(target ? { noteType: target.noteType } : {}) });
      }
      return `[${label}](${noteHref(id)})`;
    })
    .join("");
  return { markdown, links: [...seen.values()] };
}

/** Clickable Note pills rendered for `[[note:<id>]]` references in Markdown content. */
export function NoteLinkPills(props: { readonly links: readonly ResolvedNoteLink[] }) {
  return (
    <If when={props.links.length > 0}>
      <View testID="issue-note-links" class="mt-2 flex-row flex-wrap items-center gap-1.5">
        <Each of={props.links} key={(n) => n.id}>
          {(n) => (
            <A
              href={noteHref(n().id)}
              testID={`issue-note-link-${n().id}`}
              class="flex-row items-center gap-1.5 rounded-full border border-line bg-side px-2.5 py-0.5 hover:border-faint hover:bg-hover focus-visible:outline-2 focus-visible:outline-focus"
            >
              <Icon name={n().noteType ? noteTypeIcon[n().noteType!] : "notes"} size={12} tone="muted" />
              <Text class="max-w-56 truncate text-xs font-medium text-ink">{n().label}</Text>
            </A>
          )}
        </Each>
      </View>
    </If>
  );
}

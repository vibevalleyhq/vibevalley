import { effect, keymap, untracked, View, type JSX } from "nsh";

import type { NoteType } from "@vibevalley/protocol";

import { toast } from "../../../design/toasts";
import { reasonOf } from "../../../infra/api";
import { useQueryClient } from "../../../infra/query";
import { useLocation, useRouter } from "../../../infra/router";
import {
  activeNoteType,
  contentBrowseBucket,
  contentPresenting,
  contentSidebarOpen,
  openContentSearch,
  openTemplatePicker,
  recordContentPath,
  templatePickerContextFor,
} from "../../../infra/state/contentNav";
import { noteHref, noteTypeLabel } from "../NoteCard";
import { createTypedNote } from "../store";
import { ContentSearchModal } from "./ContentSearchModal";
import { ContentSidebar } from "./ContentSidebar";
import { TemplateModal } from "./TemplateModal";

export function ContentShell(props: { children: JSX.Element }) {
  const location = useLocation();
  const router = useRouter();
  const queries = useQueryClient();

  effect(() => {
    const loc = location();
    recordContentPath(loc.pathname, loc.search);
  });

  const contextualNoteType = (): NoteType => {
    if (untracked(location).pathname.startsWith("/notes/")) {
      return untracked(activeNoteType) ?? "doc";
    }
    const bucket = untracked(contentBrowseBucket);
    return bucket.kind === "notes" && bucket.noteType !== undefined ? bucket.noteType : "doc";
  };

  keymap.bind("mod+\\", () => contentSidebarOpen.update((open) => !open), { when: "always" });
  keymap.bind(
    "mod+n",
    () => {
      const nt = contextualNoteType();
      void createTypedNote(nt, noteTypeLabel(nt))
        .then((made) => {
          void queries.invalidate({ prefix: ["notes"] });
          router.navigate(noteHref(made.id));
        })
        .catch((e) => toast(reasonOf(e), "bad"));
    },
    { when: "notEditing" },
  );
  keymap.bind(
    "mod+shift+n",
    () => openTemplatePicker(templatePickerContextFor(contentBrowseBucket(), location().pathname.startsWith("/notes/") ? activeNoteType() : undefined)),
    { when: "notEditing" },
  );
  keymap.bind("mod+f", () => openContentSearch(), { when: "notEditing" });

  return (
    <View testID="content-shell" class="h-full min-h-0 min-w-0 flex-1 flex-row overflow-hidden">
      <If when={contentSidebarOpen.get() && !contentPresenting()}>
        <ContentSidebar />
      </If>
      <View class="min-h-0 min-w-0 flex-1">{props.children}</View>
      <TemplateModal />
      <ContentSearchModal />
    </View>
  );
}

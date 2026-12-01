import "../../../infra/polyfill";
import { mount, signal, View } from "nsh";

import { setLocale } from "@vibevalley/i18n";
import "@vibevalley/i18n/catalogs";
import type { Note } from "@vibevalley/protocol";
import { noteId } from "@vibevalley/protocol/schema";

import { DocCoverBanner } from "./DocCoverBanner";

setLocale("en");

const noteFor = (id: string): Note => ({
  id: noteId(id),
  title: id,
  noteType: "doc",
  sortOrder: 1,
  by: "w1",
  byName: "w1",
  version: 0,
  seq: 1,
  versions: [],
  at: 0,
  updated: 0,
});

function CoverBench() {
  const note = signal(noteFor("cover-a"));
  // Switches the note without a press: a press outside would close the picker by itself.
  setTimeout(() => note.set(noteFor("cover-b")), 5_000);
  return (
    <View class="w-160 gap-4 bg-page p-4">
      <DocCoverBanner note={note()} onOpenAiImage={() => undefined} />
    </View>
  );
}

mount(() => <CoverBench />);

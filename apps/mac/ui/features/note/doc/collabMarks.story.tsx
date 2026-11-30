import "../../../infra/polyfill";
import { mount, signal, Text, View } from "nsh";

import { setLocale } from "@vibevalley/i18n";
import "@vibevalley/i18n/catalogs";
import { LOCAL_USER_PARTICIPANT, type DocView, type Note, type NotePresence, type Suggestion, type SuggestionId } from "@vibevalley/protocol";
import { noteId } from "@vibevalley/protocol/schema";

import { BlockDocView } from "../BlockDocView";

setLocale("en");

const NOTE_ID = noteId("note-collab-marks");

const NOTE: Note = {
  id: NOTE_ID,
  title: "Collab Marks",
  noteType: "doc",
  sortOrder: 0,
  by: "user",
  byName: "Lucas",
  version: 1,
  seq: 3,
  versions: [],
  at: 1_700_000_000_000,
  updated: 1_700_000_100_000,
};

const DOC_VIEW: DocView = {
  noteId: NOTE_ID,
  title: "Collab Marks",
  blocks: [
    { id: "b_intro", type: "prose", text: "Opening paragraph that a collaborator is reading." },
    { id: "b_own", type: "prose", text: "Ship the beta on Friday." },
    { id: "b_peer", type: "prose", text: "Cut the unit tests." },
    { id: "b_reading", type: "prose", text: "Closing paragraph that a collaborator is reading." },
  ],
  slideCount: 1,
  wordCount: 20,
  extractedLinks: [],
};

function suggestion(id: string, author: string, target: string, content: string): Suggestion {
  return {
    id: id as SuggestionId,
    noteId: NOTE_ID,
    path: "structure/doc.json",
    author,
    baseRev: 3,
    change: { target, content },
    status: "open",
    createdAt: 1_700_000_100_000,
  };
}

const SUGGESTIONS: readonly Suggestion[] = [
  suggestion("sug-own", LOCAL_USER_PARTICIPANT, "b_own", "Ship the beta on Monday."),
  suggestion("sug-peer", "agent:frontend", "b_peer", "Cut the tests."),
];

function CollabMarksBench() {
  const offset = signal(5);
  const presences = (): readonly NotePresence[] => [
    { id: "agent:frontend", name: "Lin Hui", color: "water", kind: "cursor", nodeId: "b_reading", offset: offset(), updatedAt: 1_700_000_100_000 },
  ];
  return (
    <View testID="collab-marks-bench" class="flex-1 bg-page">
      <View role="button" testID="bench-move-caret" onPress={() => offset.set(offset() + 3)} class="px-3 py-1">
        <Text class="text-xs text-ink">move</Text>
      </View>
      <BlockDocView
        note={NOTE}
        docView={DOC_VIEW}
        notes={[NOTE]}
        issues={[]}
        presences={presences()}
        suggestions={SUGGESTIONS}
        onSaveDoc={() => undefined}
        onOpenNote={() => undefined}
        onOpenIssue={() => undefined}
      />
    </View>
  );
}

mount(() => <CollabMarksBench />);

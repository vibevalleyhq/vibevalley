import "../../../infra/polyfill";
import { mount, View } from "nsh";

import { setLocale } from "@vibevalley/i18n";
import "@vibevalley/i18n/catalogs";
import type { DocBlock, DocView, Note } from "@vibevalley/protocol";
import { noteId } from "@vibevalley/protocol/schema";

import { coreBridge, setCoreBridgeForTest } from "../../../infra/rich";
import { BlockDocView } from "../BlockDocView";

setLocale("en");

// Headless `nsh test` has no `VvCore`; this counts like Rust's `list_ordinals` so numbered items show numbers there too.
if (coreBridge()?.docListOrdinals === undefined) {
  setCoreBridgeForTest({
    ...coreBridge(),
    docListOrdinals: (numbered) => {
      let run = 0;
      return numbered.map((n) => (run = n ? run + 1 : 0));
    },
  });
}

const NOTE_ID = noteId("note-doc-tree");

const NOTE: Note = {
  id: NOTE_ID,
  title: "Release checklist",
  noteType: "doc",
  sortOrder: 0,
  by: "user",
  byName: "Lucas",
  version: 1,
  seq: 1,
  versions: [],
  at: 1_700_000_000_000,
  updated: 1_700_000_000_000,
};

export const TREE_BLOCKS: readonly DocBlock[] = [
  {
    id: "t_b1",
    type: "bulleted",
    text: "Desktop build",
    children: [
      { id: "t_b1a", type: "bulleted", text: "Sign the app", children: [{ id: "t_b1a1", type: "bulleted", text: "Notarize" }] },
      { id: "t_b1b", type: "bulleted", text: "Upload the dmg" },
    ],
  },
  { id: "t_b2", type: "bulleted", text: "Mobile build" },
  { id: "t_n1", type: "numbered", text: "Freeze main" },
  {
    id: "t_n2",
    type: "numbered",
    text: "Run the release checks",
    children: [
      { id: "t_n2a", type: "numbered", text: "just pr" },
      { id: "t_n2b", type: "numbered", text: "just vdp all" },
    ],
  },
  { id: "t_n3", type: "numbered", text: "Tag the release" },
  {
    id: "t_t1",
    type: "todo",
    checked: false,
    text: "Write the changelog",
    children: [
      { id: "t_t1a", type: "todo", checked: true, text: "Collect merged PRs" },
      { id: "t_t1b", type: "todo", checked: false, text: "Group by area" },
    ],
  },
  {
    id: "t_g1",
    type: "toggle",
    title: "If the release goes wrong",
    children: [
      { id: "t_g1p", type: "prose", text: "Re-point the update feed to the previous build." },
      { id: "t_g1b", type: "bulleted", text: "Keep the old dmg for a week" },
    ],
  },
  {
    id: "t_c1",
    type: "columns",
    children: [
      {
        id: "t_c1l",
        type: "column",
        children: [
          { id: "t_c1l_h", type: "heading", level: 3, text: "Owners" },
          { id: "t_c1l_b", type: "bulleted", text: "Desktop: Lucas" },
        ],
      },
      {
        id: "t_c1r",
        type: "column",
        children: [
          { id: "t_c1r_h", type: "heading", level: 3, text: "Dates" },
          { id: "t_c1r_n", type: "numbered", text: "Code freeze Monday" },
        ],
      },
    ],
  },
  { id: "t_tail", type: "prose", text: "" },
];

const DOC_VIEW: DocView = { noteId: NOTE_ID, title: NOTE.title, blocks: [...TREE_BLOCKS], slideCount: 1, wordCount: 40, extractedLinks: [] };

mount(() => (
  <View testID="doc-tree-bench" class="flex-1 bg-page">
    <BlockDocView note={NOTE} docView={DOC_VIEW} notes={[NOTE]} issues={[]} onSaveDoc={() => {}} onOpenNote={() => {}} onOpenIssue={() => {}} />
  </View>
));

import "../../../infra/polyfill";
import { mount, View } from "nsh";

import { setLocale } from "@vibevalley/i18n";
import "@vibevalley/i18n/catalogs";
import { type BaseRow, type BaseViewSnapshot, LOCAL_USER_PARTICIPANT, type Note } from "@vibevalley/protocol";
import { noteId as toNoteId } from "@vibevalley/protocol/schema";

import { createSlices, SlicesContext } from "../../../infra/frame";
import { QueryProvider } from "../../../infra/query";
import { BaseView } from "./BaseView";

setLocale("en");

const NOW = 1_764_300_000_000;
const BASE_NOTE: Note = {
  id: toNoteId("note-base-virt"),
  title: "Virtualized Base",
  noteType: "base",
  sortOrder: 0,
  by: LOCAL_USER_PARTICIPANT,
  byName: "You",
  version: 1,
  seq: 1,
  versions: [],
  at: NOW,
  updated: NOW,
};

const ROWS: BaseRow[] = Array.from({ length: 200 }, (_, i): BaseRow => ({
  id: `r-${i}`,
  noteId: toNoteId(`note-row-${i}`),
  createdAt: NOW - i * 1000,
  updatedAt: NOW - i * 1000,
  cells: {
    c_title: { _tag: "text", value: `Row ${i}` },
    c_score: { _tag: "number", value: i * 10 },
    c_status: { _tag: "text", value: i % 2 === 0 ? "todo" : "done" },
  },
}));

const SNAPSHOT: BaseViewSnapshot = {
  noteId: BASE_NOTE.id,
  activeSheetId: "sheet1",
  activeViewId: "table",
  activeViewKind: "table",
  sheets: [{ id: "sheet1", name: "Tasks", rowCount: ROWS.length }],
  views: [{ id: "table", name: "Table", kind: "table" }],
  activeView: { id: "table", name: "Table", kind: "table" },
  columns: [
    { id: "c_title", name: "Title", kind: "text", isPrimary: true, width: 180 },
    { id: "c_score", name: "Score", kind: "number", width: 100 },
    {
      id: "c_status",
      name: "Status",
      kind: "select",
      width: 120,
      options: [
        { value: "todo", label: "Todo", color: "sky" },
        { value: "done", label: "Done", color: "sage" },
      ],
    },
  ],
  primaryColumnId: "c_title",
  rows: ROWS,
  totalRows: ROWS.length,
  groups: [],
  summaries: [],
};

const slices = createSlices();

function BaseVirtStory() {
  return (
    <SlicesContext.Provider value={slices}>
      <QueryProvider>
        <View class="h-full w-full bg-page">
          <BaseView
            note={BASE_NOTE}
            snapshot={SNAPSHOT}
            notes={[BASE_NOTE]}
            issues={[]}
            onSelectView={() => {}}
            onUpsertRow={() => {}}
            onRunAgentColumn={async () => {}}
            onOpenNote={() => {}}
            onOpenIssue={() => {}}
          />
        </View>
      </QueryProvider>
    </SlicesContext.Provider>
  );
}

mount(() => <BaseVirtStory />);

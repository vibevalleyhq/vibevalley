import "../../infra/polyfill";
import { expect, open, test } from "nsh/test";

import { setLocale } from "@vibevalley/i18n";
import "@vibevalley/i18n/catalogs";
import { LOCAL_USER_PARTICIPANT, type Note, type NoteId } from "@vibevalley/protocol";

import { fakeHost } from "../../fixtures/fakeHost";
import { SCENARIO_NOW, scenarios } from "../../fixtures/scenarios";

function makeNotes(count: number): readonly Note[] {
  const out: Note[] = [];
  for (let i = 0; i < count; i++) {
    const isChild = i > 0 && i % 5 !== 0;
    const parentIdx = Math.floor(i / 5) * 5;
    out.push({
      id: `pt-${i}` as NoteId,
      title: `Page ${i}`,
      noteType: "doc",
      sortOrder: i,
      ...(isChild ? { parentId: `pt-${parentIdx}` as NoteId } : {}),
      by: LOCAL_USER_PARTICIPANT,
      byName: "You",
      version: 0,
      seq: 1,
      versions: [],
      at: SCENARIO_NOW - i * 1000,
      updated: SCENARIO_NOW - i * 1000,
    });
  }
  return out;
}

function countMountedTreeRows(app: Awaited<ReturnType<typeof open>>, total: number): number {
  let n = 0;
  for (let i = 0; i < total; i++) {
    if (app.count(`id:page-tree-row-pt-${i}`) > 0) n++;
  }
  return n;
}

test("PageTree flattens visible hierarchy and virtualizes rows inside ContentSidebar", async () => {
  setLocale("en");
  const notes = makeNotes(200);
  const fake = fakeHost(scenarios.typical, { route: `/notes/${notes[0].id}`, locale: "en" });
  fake.respond("note.get", () => notes[0]);
  fake.respond("note.list", () => notes);
  fake.respond("note.type.list", () => []);
  fake.respond("host.appletList", () => []);
  fake.respond("note.doc.view", () => ({
    noteId: notes[0].id,
    title: notes[0].title,
    slideCount: 1,
    wordCount: 5,
    extractedLinks: [],
    blocks: [],
  }));
  fake.respond("note.history.list", () => []);
  fake.respond("note.suggestion.list", () => []);
  fake.respond("note.collab.presence", () => []);

  const app = await open("../../app/main.tsx", {
    width: 1280,
    height: 600,
    colorScheme: "light",
    platform: "macos",
    clock: { time: SCENARIO_NOW },
    host: fake.options,
  });

  await fake.pumpUntil(app, () => app.count("id:page-tree-row-pt-0") === 1);
  const initialMounted = countMountedTreeRows(app, 200);
  expect(initialMounted).toBeGreaterThan(0);
  expect(initialMounted).toBeLessThan(80);
  expect(app.count("id:page-tree-row-pt-199")).toBe(0);

  // Collapsing root pt-0 hides its children pt-1..pt-4 from the flattened list.
  expect(app.count("id:page-tree-row-pt-1")).toBe(1);
  await app.press("id:page-tree-toggle-pt-0");
  await fake.pumpUntil(app, () => app.count("id:page-tree-row-pt-1") === 0);

  // Scrolling the sidebar scroll container mounts deeper tree rows and unmounts top rows.
  await app.scroll("id:content-sidebar", 3000);
  const afterScrollMounted = countMountedTreeRows(app, 200);
  expect(afterScrollMounted).toBeGreaterThan(0);
  expect(afterScrollMounted).toBeLessThan(80);
  expect(app.count("id:page-tree-row-pt-0")).toBe(0);
});

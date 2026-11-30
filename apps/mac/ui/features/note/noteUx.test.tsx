import "../../infra/polyfill";
import { expect, open, test } from "nsh/test";

import { setLocale, t } from "@vibevalley/i18n";
import "@vibevalley/i18n/catalogs";
import { LOCAL_USER_PARTICIPANT, type Note, type NoteId } from "@vibevalley/protocol";

import { fakeHost, type FakeHost } from "../../fixtures/fakeHost";
import { responses as noteResponses } from "../../fixtures/notes";
import { SCENARIO_NOW, scenarios } from "../../fixtures/scenarios";

async function mountNoteRoute(route: string, configure?: (fake: FakeHost) => void) {
  const fake = fakeHost(scenarios.typical, { route, locale: "en" });
  for (const [op, answer] of Object.entries(noteResponses)) {
    fake.respond(op, answer);
  }
  configure?.(fake);
  const app = await open("../../app/main.tsx", {
    width: 1280,
    height: 800,
    colorScheme: "light",
    platform: "macos",
    clock: { time: SCENARIO_NOW },
    host: fake.options,
  });
  await fake.pumpUntil(app, () => app.count("id:note-header") === 1);
  return { app, fake };
}

test("NotePage opens directory files mode and history panel via header controls", async () => {
  setLocale("en");
  const nid = "art-login" as NoteId;
  const { app, fake } = await mountNoteRoute(`/notes/${nid}`);

  expect(app.count("id:note-title")).toBe(1);
  expect(app.texts()).toContain("登录流程");
  expect(app.count("id:note-version-badge")).toBe(1);

  await app.press("id:collab-toggle-history");
  await fake.pumpUntil(app, () => app.count("id:note-history-panel") === 1);

  await app.press("id:note-more");
  await fake.pumpUntil(app, () => app.count("id:note-view-mode") === 1);
  await app.press("id:note-view-mode");
  await fake.pumpUntil(app, () => app.count("id:note-directory-view") === 1);
});

test("Note header keeps history, chat and more; pin, presenter, applet and delete live in the more menu", async () => {
  setLocale("en");
  const nid = "art-login" as NoteId;
  const { app, fake } = await mountNoteRoute(`/notes/${nid}`);

  expect(app.count("id:collab-toggle-history")).toBe(1);
  expect(app.count("id:note-rail-toggle")).toBe(1);
  expect(app.count("id:note-header-pin")).toBe(0);
  expect(app.count("id:note-header-presenter")).toBe(0);
  expect(app.count("id:note-install-applet")).toBe(0);

  await app.press("id:note-more");
  await fake.pumpUntil(app, () => app.count("id:note-pin") === 1);
  await app.press("id:note-delete");
  await fake.pumpUntil(app, () => app.count("id:note-delete-dialog") === 1);
  expect(app.texts()).toContain(t("web.note.page.deleteDetail"));
  await app.press(`id:note-delete-dialog >> text:${t("web.base.verb.cancel")}`);
  await fake.pumpUntil(app, () => app.count("id:note-delete-dialog") === 0);
  expect(fake.calls.some((c) => c.op === "note.delete")).toBe(false);

  await app.press("id:note-more");
  await fake.pumpUntil(app, () => app.count("id:note-delete") === 1);
  await app.press("id:note-delete");
  await fake.pumpUntil(app, () => app.count("id:note-delete-sure") === 1);
  await app.press("id:note-delete-sure");
  await fake.pumpUntil(app, () => fake.calls.some((c) => c.op === "note.delete"));
  expect(fake.calls.find((c) => c.op === "note.delete")?.payload).toEqual({ id: nid });
});

test("PageTree lists hierarchy and triggers note.create for root notes", async () => {
  setLocale("en");
  const rootNote: Note = {
    id: "note-root-1" as NoteId,
    title: "Engineering Hub",
    noteType: "doc",
    sortOrder: 1,
    by: LOCAL_USER_PARTICIPANT,
    byName: "You",
    version: 0,
    seq: 1,
    versions: [],
    at: SCENARIO_NOW - 60_000,
    updated: SCENARIO_NOW - 60_000,
  };
  const { app, fake } = await mountNoteRoute(`/notes/${rootNote.id}`, (f) => {
    f.respond("note.get", () => rootNote);
    f.respond("note.list", () => [rootNote]);
  });

  expect(app.count("id:page-tree")).toBe(1);
  expect(app.count("id:page-tree-item-note-root-1")).toBe(1);
  expect(app.texts()).toContain("Engineering Hub");

  await app.press("id:page-tree-add-root");
  await fake.pumpUntil(app, () => app.count("id:page-tree-add-root-doc") === 1);
  fake.clearCalls();
  await app.press("id:page-tree-add-root-doc");
  await fake.pumpUntil(app, () => fake.calls.some((c) => c.op === "note.create"));
  expect(fake.calls.find((c) => c.op === "note.create")?.payload).toMatchObject({ noteType: "doc" });
});

test("PresenterPage renders styled callout, quote, todo, toggle, and code blocks", async () => {
  setLocale("en");
  const richNote: Note = {
    id: "note-pres-rich" as NoteId,
    title: "Architecture Deck",
    noteType: "doc",
    sortOrder: 1,
    by: LOCAL_USER_PARTICIPANT,
    byName: "You",
    version: 1,
    seq: 1,
    versions: [],
    at: SCENARIO_NOW - 60_000,
    updated: SCENARIO_NOW - 60_000,
  };
  const fake = fakeHost(scenarios.typical, { route: `/present?note=${richNote.id}&v=1`, locale: "en" });
  for (const [op, answer] of Object.entries(noteResponses)) {
    fake.respond(op, answer);
  }
  fake.respond("note.get", () => richNote);
  fake.respond("note.list", () => [richNote]);
  fake.respond("note.doc.view", () => ({
    noteId: richNote.id,
    title: richNote.title,
    slideCount: 1,
    wordCount: 20,
    extractedLinks: [],
    blocks: [
      { id: "h1", type: "heading", level: 1, text: "Architecture Deck" },
      { id: "c1", type: "callout", tone: "tip", title: "Key Win", text: "Single persistence boundary." },
      { id: "q1", type: "quote", text: "Simplicity is prerequisite for reliability.", attribution: "Dijkstra" },
      { id: "t1", type: "todo", checked: true, text: "Verify rich presenter blocks" },
      { id: "tg1", type: "toggle", title: "Migration Notes", text: "Zero downtime rollout." },
      { id: "cd1", type: "code", language: "rust", code: "fn main() {}" },
    ],
  }));

  const app = await open("../../app/main.tsx", {
    width: 1280,
    height: 800,
    colorScheme: "light",
    platform: "macos",
    clock: { time: SCENARIO_NOW },
    host: fake.options,
  });
  await fake.pumpUntil(app, () => app.count("id:presenter-block-callout-c1") === 1);
  expect(app.count("id:presenter-block-quote-q1")).toBe(1);
  expect(app.count("id:presenter-block-todo-t1")).toBe(1);
  expect(app.count("id:presenter-block-toggle-tg1")).toBe(1);
  expect(app.count("id:presenter-block-code-cd1")).toBe(1);
  const texts = app.texts();
  expect(texts).toContain("Key Win");
  expect(texts).toContain("— Dijkstra");
  expect(texts).toContain("fn main() {}");
});

test("NotePage header tags suggestion mode only while your own edits wait as open suggestions", async () => {
  setLocale("en");
  const nid = "art-login" as NoteId;
  const sug = (id: string, author: string) => ({
    id,
    noteId: nid,
    path: "structure/doc.json",
    author,
    baseRev: 1,
    change: { content: "x" },
    status: "open",
    createdAt: SCENARIO_NOW,
  });

  const peerOnly = await mountNoteRoute(`/notes/${nid}`, (fake) => {
    fake.respond("note.suggestion.list", () => [sug("sug-peer", "agent:frontend")]);
  });
  await peerOnly.fake.pump(peerOnly.app);
  expect(peerOnly.app.count("id:note-suggest-mode")).toBe(0);

  const own = await mountNoteRoute(`/notes/${nid}`, (fake) => {
    fake.respond("note.suggestion.list", () => [sug("sug-own", LOCAL_USER_PARTICIPANT), sug("sug-peer", "agent:frontend")]);
  });
  await own.fake.pumpUntil(own.app, () => own.app.count("id:note-suggest-mode") === 1);
  expect(own.app.count(`id:note-suggest-mode >> text:${t("web.note.page.suggestMode")}`)).toBe(1);
});

test("PageTree shows the expand toggle over the page icon, indents children one step and toggles them", async () => {
  setLocale("en");
  const base = {
    noteType: "doc" as const,
    by: LOCAL_USER_PARTICIPANT,
    byName: "You",
    version: 0,
    seq: 1,
    versions: [],
    at: SCENARIO_NOW - 60_000,
    updated: SCENARIO_NOW - 60_000,
  };
  const parent: Note = { ...base, id: "tree-parent" as NoteId, title: "Parent Page", sortOrder: 1 };
  const child: Note = { ...base, id: "tree-child" as NoteId, title: "Child Page", sortOrder: 1, parentId: parent.id };
  const { app, fake } = await mountNoteRoute(`/notes/${parent.id}`, (f) => {
    f.respond("note.get", () => parent);
    f.respond("note.list", () => [parent, child]);
  });
  await fake.pumpUntil(app, () => app.count("id:page-tree-item-tree-child") === 1);

  const toggle = app.layout("id:page-tree-toggle-tree-parent")!;
  const item = app.layout("id:page-tree-item-tree-parent")!;
  const childItem = app.layout("id:page-tree-item-tree-child")!;
  expect(Math.abs(toggle.x - item.x)).toBeLessThanOrEqual(1);
  expect(Math.round(childItem.x - item.x)).toBe(12);

  await app.press("id:page-tree-toggle-tree-parent");
  await fake.pumpUntil(app, () => app.count("id:page-tree-item-tree-child") === 0);
});

test("PageTree mounts row menu and reparent submenus lazily only when a row menu opens", async () => {
  setLocale("en");
  const base = {
    noteType: "doc" as const,
    by: LOCAL_USER_PARTICIPANT,
    byName: "You",
    version: 0,
    seq: 1,
    versions: [],
    at: SCENARIO_NOW - 60_000,
    updated: SCENARIO_NOW - 60_000,
  };
  const notes: Note[] = ["n1", "n2", "n3", "n4"].map((id, idx) => ({
    ...base,
    id: id as NoteId,
    title: `Page ${idx + 1}`,
    sortOrder: idx,
  }));
  const { app, fake } = await mountNoteRoute(`/notes/${notes[0].id}`, (f) => {
    f.respond("note.get", () => notes[0]);
    f.respond("note.list", () => notes);
  });
  await fake.pumpUntil(app, () => app.count("id:page-tree-item-n4") === 1);

  // While closed, zero row menu items or reparent submenus should be mounted.
  for (const n of notes) {
    expect(app.count(`id:page-tree-add-child-${n.id}`)).toBe(0);
    expect(app.count(`id:page-tree-reparent-${n.id}`)).toBe(0);
  }

  // Opening n1's menu mounts only n1's menu items and reparent submenu.
  await app.press("id:page-tree-more-n1");
  await fake.pumpUntil(app, () => app.count("id:page-tree-reparent-n1") === 1);
  expect(app.count("id:page-tree-add-child-n1")).toBe(1);
  expect(app.count("id:page-tree-reparent-n2")).toBe(0);
  expect(app.count("id:page-tree-add-child-n2")).toBe(0);
});

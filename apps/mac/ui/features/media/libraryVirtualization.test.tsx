import "../../infra/polyfill";
import { expect, open, test } from "nsh/test";

import { setLocale } from "@vibevalley/i18n";
import "@vibevalley/i18n/catalogs";
import { type LibraryItem, LOCAL_USER_PARTICIPANT, type Note } from "@vibevalley/protocol";
import { noteId } from "@vibevalley/protocol/schema";

import { fakeHost } from "../../fixtures/fakeHost";
import { SCENARIO_NOW, scenarios } from "../../fixtures/scenarios";

function makeNotes(count: number): readonly Note[] {
  return Array.from({ length: count }, (_, i) => ({
    id: noteId(`lib-n-${i}`),
    title: `Note ${i}`,
    noteType: "doc" as const,
    sortOrder: i,
    by: LOCAL_USER_PARTICIPANT,
    byName: "You",
    version: 1,
    seq: 1,
    versions: [],
    at: SCENARIO_NOW - i * 1000,
    updated: SCENARIO_NOW - i * 1000,
  }));
}

function makeMedia(count: number): readonly LibraryItem[] {
  return Array.from({ length: count }, (_, i) => ({
    attachment: { id: `lib-m-${i}`, name: `asset-${i}.png`, type: "image/png", size: 1024 },
    origin: { kind: "uploaded" as const },
    addedAt: SCENARIO_NOW - i * 1000,
    lastAt: SCENARIO_NOW - i * 1000,
  }));
}

function countMountedNotes(app: Awaited<ReturnType<typeof open>>, total: number): number {
  let n = 0;
  for (let i = 0; i < total; i++) {
    if (app.count(`id:library-note-lib-n-${i}`) > 0) n++;
  }
  return n;
}

test("LibraryPage NoteTiles virtualizes large note grids and mounts deeper cards on scroll", async () => {
  setLocale("en");
  const notes = makeNotes(120);
  const fake = fakeHost(scenarios.typical, { route: "/library", locale: "en" });
  fake.respond("note.list", () => notes);
  fake.respond("library.item.list", () => []);
  fake.respond("note.type.list", () => []);
  fake.respond("host.appletList", () => []);

  const app = await open("../../app/main.tsx", {
    width: 1280,
    height: 600,
    colorScheme: "light",
    platform: "macos",
    clock: { time: SCENARIO_NOW },
    host: fake.options,
  });

  await fake.pumpUntil(app, () => app.count("id:library-note-lib-n-0") === 1);
  const initialMounted = countMountedNotes(app, 120);
  expect(initialMounted).toBeGreaterThan(0);
  expect(initialMounted).toBeLessThan(60);
  expect(app.count("id:library-note-lib-n-119")).toBe(0);

  await app.scroll("id:library-grid", 4000);
  const afterScrollMounted = countMountedNotes(app, 120);
  expect(afterScrollMounted).toBeGreaterThan(0);
  expect(afterScrollMounted).toBeLessThan(60);
  expect(app.count("id:library-note-lib-n-0")).toBe(0);
});

test("LibraryPage Tiles virtualizes large media grids and mounts deeper tiles on scroll", async () => {
  setLocale("en");
  const media = makeMedia(200);
  const fake = fakeHost(scenarios.typical, { route: "/library", locale: "en" });
  fake.respond("note.list", () => []);
  fake.respond("library.item.list", () => media);
  fake.respond("note.type.list", () => []);
  fake.respond("host.appletList", () => []);

  const app = await open("../../app/main.tsx", {
    width: 1280,
    height: 600,
    colorScheme: "light",
    platform: "macos",
    clock: { time: SCENARIO_NOW },
    host: fake.options,
  });

  await fake.pumpUntil(app, () => app.count("id:library-media-pin-lib-m-0") === 1);
  const initialTiles = app.count("id:library-item");
  expect(initialTiles).toBeGreaterThan(0);
  expect(initialTiles).toBeLessThan(80);
  expect(app.count("id:library-media-pin-lib-m-199")).toBe(0);

  await app.scroll("id:library-grid", 3600);
  const afterScrollTiles = app.count("id:library-item");
  expect(afterScrollTiles).toBeGreaterThan(0);
  expect(afterScrollTiles).toBeLessThan(80);
  expect(app.count("id:library-media-pin-lib-m-0")).toBe(0);
});

import "../../infra/polyfill";
import { expect, open, test } from "nsh/test";

import { setLocale, t } from "@vibevalley/i18n";
import "@vibevalley/i18n/catalogs";
import { type LibraryItem, LOCAL_USER_PARTICIPANT, type Note, type NotePreview, type NoteType, type SliceBundle } from "@vibevalley/protocol";
import { noteId } from "@vibevalley/protocol/schema";

import { withBoardIssues } from "../../fixtures/board";
import { fakeHost, type FakeHost } from "../../fixtures/fakeHost";
import { SCENARIO_NOW, scenarios } from "../../fixtures/scenarios";
import { installWikilinkBridgeStub } from "../../fixtures/wikilinks";
import { durationText } from "./items";
import { cleanPreviewText } from "./NotePreview";
import { noteMetaLine } from "./Tiles";

installWikilinkBridgeStub();

function makeNote(over: {
  readonly id: string;
  readonly title: string;
  readonly noteType: NoteType;
  readonly by?: string;
  readonly byName?: string;
  readonly version?: number;
  readonly seq?: number;
  readonly preview?: NotePreview;
  readonly cover?: Note["cover"];
}): Note {
  return {
    id: noteId(over.id),
    title: over.title,
    noteType: over.noteType,
    sortOrder: 0,
    by: over.by ?? LOCAL_USER_PARTICIPANT,
    byName: over.byName ?? "You",
    version: over.version ?? 0,
    seq: over.seq ?? 1,
    versions: [],
    at: SCENARIO_NOW - 60_000,
    updated: SCENARIO_NOW - 60_000,
    ...(over.preview !== undefined ? { preview: over.preview } : {}),
    ...(over.cover !== undefined ? { cover: over.cover } : {}),
  };
}

async function mountLibrary(
  notes: readonly Note[],
  configure?: (fake: FakeHost) => void,
  opts?: { readonly colorScheme?: "light" | "dark"; readonly state?: SliceBundle },
) {
  const fake = fakeHost({ state: opts?.state ?? scenarios.typical.state, responses: scenarios.typical.responses }, { route: "/library", locale: "en" });
  fake.respond("note.list", () => notes);
  fake.respond("note.type.list", () => []);
  fake.respond("host.appletList", () => []);
  configure?.(fake);
  const app = await open("../../app/main.tsx", {
    width: 1280,
    height: 800,
    colorScheme: opts?.colorScheme ?? "light",
    platform: "macos",
    clock: { time: SCENARIO_NOW },
    host: fake.options,
  });
  await fake.pumpUntil(app, () => app.count("id:library-notes") === 1);
  return { app, fake };
}

test("noteMetaLine shows localized 'You' for human user, agent display name, and version only when > 1", () => {
  setLocale("en");
  const mineV1 = makeNote({ id: "n-mine-1", title: "Spec", noteType: "doc", by: LOCAL_USER_PARTICIPANT, byName: "用户", version: 1 });
  const lineMineV1 = noteMetaLine(mineV1, SCENARIO_NOW);
  expect(lineMineV1).toContain(t("web.note.types.doc"));
  expect(lineMineV1).toContain(t("web.note.blocks.user"));
  expect(lineMineV1).not.toContain("用户");
  expect(lineMineV1).not.toContain(t("web.library.inspector.versionBadge", { version: 1 }));

  const mineV2 = makeNote({ id: "n-mine-2", title: "Spec", noteType: "doc", by: LOCAL_USER_PARTICIPANT, byName: "LocalUser", version: 2 });
  const lineMineV2 = noteMetaLine(mineV2, SCENARIO_NOW);
  expect(lineMineV2).toContain(t("web.note.blocks.user"));
  expect(lineMineV2).not.toContain("LocalUser");
  expect(lineMineV2).toContain(t("web.library.inspector.versionBadge", { version: 2 }));

  const agent = makeNote({ id: "n-agent", title: "Tracker", noteType: "base", by: "w1", byName: "Alex", version: 1 });
  const lineAgent = noteMetaLine(agent, SCENARIO_NOW);
  expect(lineAgent).toContain(t("web.note.types.base"));
  expect(lineAgent).toContain("Alex");
  expect(lineAgent).not.toContain(t("web.library.inspector.versionBadge", { version: 1 }));
});

test("NoteTiles renders all 3+1 structured previews, covers, and clean installed-applet footer", async () => {
  setLocale("en");
  const allFour: readonly Note[] = [
    makeNote({
      id: "p-doc",
      title: "Architecture RFC",
      noteType: "doc",
      preview: {
        _tag: "doc",
        heading: "Core Goals",
        excerpt: "Keep storage consolidated and projections pure.",
        blockCount: 6,
        slideCount: 2,
        outline: [{ depth: 1, text: "Core Goals", kind: "heading" }],
      },
    }),
    makeNote({
      id: "p-base",
      title: "Benchmarks",
      noteType: "base",
      preview: {
        _tag: "base",
        sheetName: "QPS",
        columns: ["Case", "QPS", "P99"],
        rows: [
          ["List", "1240", "8ms"],
          ["Write", "640", "14ms"],
        ],
        totalRows: 12,
        totalCols: 3,
      },
    }),
    makeNote({
      id: "p-canvas",
      title: "System Map",
      noteType: "canvas",
      preview: {
        _tag: "canvas",
        shapes: [
          { x: 0.1, y: 0.1, w: 0.3, h: 0.25, kind: "card", label: "Gateway" },
          { x: 0.55, y: 0.45, w: 0.3, h: 0.25, kind: "sticky", label: "Core" },
        ],
        nodeCount: 2,
      },
    }),
    makeNote({
      id: "p-media",
      title: "Launch Reel",
      noteType: "media",
      preview: {
        _tag: "media",
        mediaKind: "video",
        caption: "Opening Hook",
        durationSec: 142,
      },
    }),
    makeNote({
      id: "p-doc-covered",
      title: "Synth Pad",
      noteType: "doc",
      cover: {
        path: "/tmp/demo-cover-1.png",
        url: "/api/v1/note/p-doc-covered/cover?seq=1",
        mime: "image/png",
        seq: 1,
        width: 640,
        height: 400,
        updatedAt: SCENARIO_NOW,
      },
    }),
  ];

  const { app, fake } = await mountLibrary(allFour, (fake) => {
    fake.respond("host.appletList", () => [
      {
        noteId: "p-doc-covered",
        noteType: "doc",
        appName: "Synth Pad",
        bundleId: "dev.vibevalley.applet.p-doc-covered",
        bundlePath: "/Users/demo/Applications/VibeValley Apps/Synth Pad.app",
        alwaysOnTop: false,
        installed: true,
      },
    ]);
  });

  for (const note of allFour) {
    expect(app.count(`id:library-note-${note.id}`)).toBe(1);
  }
  expect(app.count("id:library-note-cover-p-doc-covered")).toBe(1);
  expect(app.count("id:library-note-preview-p-doc-covered")).toBe(0);
  expect(app.count("id:library-note-preview-p-doc")).toBe(1);
  expect(app.count("id:library-note-open-app-p-doc-covered")).toBe(1);
  expect(app.count("id:library-note-manage-app-p-doc-covered")).toBe(1);

  const texts = app.texts();
  expect(texts).toContain("Core Goals");
  expect(texts).toContain("1240");
  expect(texts).toContain("Opening Hook");
  expect(texts).toContain("02:22");
  expect(texts).not.toContain("142.0s");
  expect(texts).not.toContain(t("web.note.applet.badgeInstalled"));

  const first = app.layout("id:library-note-p-doc");
  const second = app.layout("id:library-note-p-base");
  const third = app.layout("id:library-note-p-canvas");
  expect(first).not.toBeNull();
  expect(second).not.toBeNull();
  expect(third).not.toBeNull();
  expect(second!.y).toBe(first!.y);
  expect(third!.y).toBe(first!.y);
  expect(second!.x).toBeGreaterThan(first!.x);
  expect(third!.x).toBeGreaterThan(second!.x);
  expect(app.count("id:library-note-cover-p-doc-covered-scrim")).toBe(0);

  // Hover toolbar floats in the preview top-right corner and does not shrink or overlap the title.
  const preview = app.layout("id:library-note-preview-p-doc")!;
  const actions = app.layout("id:library-note-actions-p-doc")!;
  expect(actions.y).toBeGreaterThanOrEqual(preview.y);
  expect(actions.y + actions.height).toBeLessThanOrEqual(preview.y + preview.height);
  expect(actions.x + actions.width).toBeLessThanOrEqual(preview.x + preview.width);
  const restingTitle = app.layout("id:library-note-title-p-doc")!;
  await app.hover("id:library-note-p-doc");
  const hoveredTitle = app.layout("id:library-note-title-p-doc")!;
  expect(hoveredTitle.width).toBe(restingTitle.width);
  expect(app.count("id:library-note-actions-p-doc")).toBe(1);

  // Delete is tucked inside the card's `...` menu and requires ConfirmDialog confirmation.
  expect(app.count("id:library-note-delete-p-doc")).toBe(0);
  expect(app.count("id:library-note-more-p-doc")).toBe(1);
  await app.press("id:library-note-more-p-doc");
  await fake.pumpUntil(app, () => app.count("id:more-delete") === 1);
  await app.press("id:more-delete");
  await fake.pumpUntil(app, () => app.count("id:library-note-delete-sure") === 1);
  await app.press("id:library-note-delete-sure");
  await fake.pumpUntil(app, () => fake.calls.some((c) => c.op === "note.delete"));
});

test("cleanPreviewText strips markdown syntax, resolves wikilinks, and hides data URIs", () => {
  setLocale("en");
  const notesById = new Map([["note_abc", { title: "Roadmap Spec" }]]);
  const issuesById = new Map([["iss_9", { number: 9, title: "Fix clip" }]]);
  expect(cleanPreviewText("## **Bold** and `code` > quote with __underline__")).toBe("Bold and code > quote with underline");
  expect(
    cleanPreviewText("See [[note:note_xyz|Design Doc]], [[note:note_abc]], [[note:note_missing]], [[issue:i5]], and [[issue:iss_9]]", {
      notesById,
      issuesById,
    }),
  ).toBe(`See Design Doc, Roadmap Spec, ${t("web.note.types.doc")}, #5, and #9`);
  expect(cleanPreviewText("data:image/png;base64,iVBORw0KGgoAAAANSUhEUg==")).toBe("");
});

test("Library sidebar shows compact Notion-style nav with auto-hidden Pinned, horizontal library filter chips, and dark mode cover scrim", async () => {
  setLocale("en");
  const subset: readonly Note[] = [
    makeNote({
      id: "p-doc",
      title: "Architecture RFC",
      noteType: "doc",
      preview: {
        _tag: "doc",
        heading: "Architecture RFC",
        excerpt: "**Concise** spec referencing [[issue:i5]] and `tokens`.",
        blockCount: 2,
        slideCount: 1,
        outline: [],
      },
    }),
    makeNote({
      id: "p-doc-covered",
      title: "Synth Pad",
      noteType: "doc",
      cover: {
        path: "/tmp/demo-cover-1.png",
        url: "/api/v1/note/p-doc-covered/cover?seq=1",
        mime: "image/png",
        seq: 1,
        width: 640,
        height: 400,
        updatedAt: SCENARIO_NOW,
      },
    }),
  ];

  const { app, fake } = await mountLibrary(subset, undefined, { colorScheme: "dark" });
  expect(app.count("id:library-note-cover-p-doc-covered-scrim")).toBe(1);
  expect(app.count("id:library-type-chips")).toBe(1);
  expect(app.count("id:content-nav-note-doc")).toBe(1);
  expect(app.count("id:content-pinned-section")).toBe(0);

  // Duplicate title in DocPreview is suppressed (appears once in footer, once in PageTree = 2, not 3).
  const texts = app.texts();
  expect(texts.filter((x) => x === "Architecture RFC").length).toBe(2);
  expect(texts).toContain("Concise spec referencing #5 and tokens.");

  // Pinning a note reveals the inline Pinned section in the sidebar.
  await app.press("id:library-note-pin-p-doc");
  await fake.pumpUntil(app, () => app.count("id:content-pinned-section") === 1);
  expect(app.count("id:content-pinned-note-p-doc")).toBe(1);
});

test("LibraryPage filters notes and media by repo, issue, and channel and collapses filter bar on narrow widths", async () => {
  setLocale("en");
  const baseIssue = scenarios.typical.state.board.issues.find((i) => i.repo === "vibevalley") ?? scenarios.typical.state.board.issues[0];
  const baseSession = scenarios.typical.state.sessions.sessions[0];
  const linkedIssue = {
    ...baseIssue,
    repo: "vibevalley",
    assignments: [
      {
        id: "asgn-lib",
        issue: baseIssue.id,
        agent: "laozhou",
        assignedAt: SCENARIO_NOW - 10_000,
        executions: [{ kind: "worker" as const, session: baseSession.id, startedAt: SCENARIO_NOW - 10_000 }],
      },
    ],
  };
  const baseChat = scenarios.typical.state.collab.chat!;
  const baseChannel = baseChat.channels[0];
  const customState: SliceBundle = {
    ...scenarios.typical.state,
    board: withBoardIssues(
      scenarios.typical.state.board,
      scenarios.typical.state.board.issues.map((i) => (i.id === linkedIssue.id ? linkedIssue : i)),
    ),
    collab: {
      ...scenarios.typical.state.collab,
      chat: {
        ...baseChat,
        channels: [
          {
            ...baseChannel,
            id: "general",
            name: "general",
            title: "General",
            default: true,
            repo: "vibevalley",
          },
          {
            ...baseChannel,
            id: "marketing",
            name: "marketing",
            title: "Marketing",
            default: false,
            repo: "site",
          },
        ],
      },
    },
    sessions: {
      ...scenarios.typical.state.sessions,
      sessions: scenarios.typical.state.sessions.sessions.map((s) => (s.id === baseSession.id ? { ...s, bindings: [{ kind: "channel", id: "general" }] } : s)),
    },
  };
  const mediaItems: LibraryItem[] = [
    {
      attachment: { id: "m-vv", name: "vv-arch.png", type: "image/png", size: 256 },
      origin: { kind: "fetched", agent: "laozhou", session: baseSession.id, from: { path: "vv-arch.png" } },
      addedAt: SCENARIO_NOW - 5_000,
      lastAt: SCENARIO_NOW - 5_000,
    },
    {
      attachment: { id: "m-site", name: "site-hero.png", type: "image/png", size: 256 },
      origin: { kind: "uploaded", channel: "marketing" },
      addedAt: SCENARIO_NOW - 4_000,
      lastAt: SCENARIO_NOW - 4_000,
    },
  ];
  const { app, fake } = await mountLibrary(
    [makeNote({ id: "note-vv", title: "VV Architecture", noteType: "doc" }), makeNote({ id: "note-other", title: "Standalone Base", noteType: "base" })],
    (f) => {
      f.respond("library.item.list", mediaItems);
      f.respond("repo.list", [
        { name: "vibevalley", path: "/tmp/vibevalley", branch: "main", branches: ["main"], dirty: false, maxSessions: 4 },
        { name: "site", path: "/tmp/site", branch: "main", branches: ["main"], dirty: false, maxSessions: 2 },
      ]);
    },
    { state: customState },
  );

  expect(app.count("id:library-filter-bar")).toBe(1);
  expect(app.count("id:library-filter-repo")).toBe(1);
  expect(app.count("id:library-filter-issue")).toBe(1);
  expect(app.count("id:library-filter-channel")).toBe(1);
  expect(app.count("id:library-media-pin-m-vv")).toBe(1);
  expect(app.count("id:library-media-pin-m-site")).toBe(1);

  await app.press("id:library-filter-repo");
  await fake.pump(app);
  await app.press("text:vibevalley");
  await fake.pump(app);
  expect(app.count("id:library-media-pin-m-vv")).toBe(1);
  expect(app.count("id:library-media-pin-m-site")).toBe(0);
  expect(app.count("id:library-filter-clear")).toBe(1);

  await app.press("id:library-filter-clear");
  await fake.pump(app);
  expect(app.count("id:library-media-pin-m-site")).toBe(1);

  await app.setViewport(900, 720);
  await fake.pumpUntil(app, () => app.count("id:library-filter-popover") === 1);
  expect(app.count("id:library-filter-bar")).toBe(0);
});

test("CanvasPreview fits content bounds without half-clipped container labels and Library keeps count only on tabs", async () => {
  setLocale("en");
  const { app } = await mountLibrary([
    makeNote({
      id: "wb-bounds",
      title: "Gateway Diagram",
      noteType: "canvas",
      preview: {
        _tag: "canvas",
        shapes: [
          { x: 48, y: 84, w: 492, h: 264, kind: "container", label: "Ingress & Auth" },
          { x: 68, y: 132, w: 200, h: 88, kind: "card", label: "OAuth2 KeyLock" },
        ],
        nodeCount: 2,
      },
    }),
  ]);

  const texts = app.texts();
  // Container label renders cleanly when content bounds leave enough header clearance.
  expect(texts).toContain("Ingress & Auth");
  expect(texts).toContain("OAuth2 KeyLock");
  // Total count appears only on the tab chip, not in the sidebar or toolbar header.
  expect(app.count("id:content-nav-recent")).toBe(1);
  expect(app.count("id:library-make-btn")).toBe(0);
  expect(app.count("id:library-upload")).toBe(0);
  expect(app.count("id:library-templates-btn")).toBe(0);
});

test("durationText formats seconds consistently as mm:ss", () => {
  expect(durationText(0)).toBe("00:00");
  expect(durationText(24)).toBe("00:24");
  expect(durationText(142)).toBe("02:22");
  expect(durationText(3661)).toBe("1:01:01");
});

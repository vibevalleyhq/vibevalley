import "../../infra/polyfill";
import { expect, open, test } from "nsh/test";

import { setLocale } from "@vibevalley/i18n";
import "@vibevalley/i18n/catalogs";
import type { IssueId, NoteId } from "@vibevalley/protocol";

import { fakeHost } from "../../fixtures/fakeHost";
import { SCENARIO_NOW, scenarios } from "../../fixtures/scenarios";
import { buildMeetingViewportContext } from "./WhiteboardMeetingBar";

const BOARD_ID = "note-wb-meeting-1" as NoteId;
const MINUTES_ID = "note-doc-minutes-1" as NoteId;

const BOARD_JSON = JSON.stringify({
  version: 1,
  grid: "architectural",
  viewport: { x: 0, y: 0, zoom: 1 },
  elements: {
    frm_1: {
      id: "frm_1",
      type: "container",
      x: 48,
      y: 48,
      w: 640,
      h: 340,
      title: "Architecture",
    },
    stk_todo_1: {
      id: "stk_todo_1",
      type: "shape",
      shape: "sticky",
      category: "todo",
      parentId: "frm_1",
      x: 80,
      y: 120,
      w: 220,
      h: 112,
      title: "Ship Phase 3 wrap-up",
    },
  },
});

async function mountWhiteboardNote(locale: "en" | "zh" = "zh") {
  setLocale(locale);
  const now = SCENARIO_NOW;
  const boardNote = {
    id: BOARD_ID,
    title: "AI 会议白板",
    noteType: "canvas" as const,
    version: 1,
    seq: 2,
    sortOrder: 1,
    inTree: true,
    createdAt: now,
    updatedAt: now,
    versions: [{ version: 1, seq: 2, createdAt: now }],
  };
  const fake = fakeHost(scenarios.typical, {
    route: `/notes/${BOARD_ID}`,
    locale,
    notes: [boardNote],
  });

  const wrapUpCalls: unknown[] = [];
  const templateCalls: unknown[] = [];
  fake.respond("note.get", (p: { id: string }) => {
    if (p.id === MINUTES_ID) {
      return {
        ...boardNote,
        id: MINUTES_ID,
        title: "AI 会议白板 · Meeting Minutes",
        noteType: "doc" as const,
        parentId: BOARD_ID,
      };
    }
    return boardNote;
  });
  fake.respond("note.file.list", () => ({
    noteId: BOARD_ID,
    files: [{ path: "structure/board.json", mime: "application/json", size: BOARD_JSON.length, hash: "h1", updatedAt: now }],
  }));
  fake.respond("note.file.get", () => ({
    noteId: BOARD_ID,
    path: "structure/board.json",
    content: BOARD_JSON,
    encoding: "utf8",
    mime: "application/json",
    hash: "h1",
    size: BOARD_JSON.length,
    updatedAt: now,
  }));
  fake.respond("note.presence.update", () => null);
  fake.respond("note.suggestion.list", () => []);
  fake.respond("note.link.list", () => ({ outgoing: [], incoming: [] }));
  fake.respond("note.doc.view", () => ({
    noteId: MINUTES_ID,
    seq: 1,
    blocks: [],
    slideCount: 0,
    wordCount: 12,
    links: [],
  }));
  fake.respond("host.voiceState", () => ({
    phase: "idle",
    muted: false,
    micLevel: 0,
    problem: null,
    heard: "",
    said: "",
  }));
  fake.respond("note.canvas.meetingWrapUp", (p: unknown) => {
    wrapUpCalls.push(p);
    return {
      docId: MINUTES_ID,
      docTitle: "AI 会议白板 · Meeting Minutes",
      createdIssues: [{ id: "iss-wb-1" as IssueId, number: 401, title: "Ship Phase 3 wrap-up" }],
    };
  });
  fake.respond("note.canvas.applyTemplate", (p: { id: NoteId; template: string; mode?: string }) => {
    templateCalls.push(p);
    return {
      noteId: p.id,
      seq: 3,
      template: p.template,
      mode: p.mode ?? "apply",
      frameIds: ["tpl_z1", "tpl_z2", "tpl_z3", "tpl_z4"],
      createdIds: ["tpl_z1", "tpl_z2", "tpl_z3", "tpl_z4"],
      movedIds: p.mode === "organize" ? ["stk_todo_1"] : [],
      bounds: { x: 48, y: 48, w: 1724, h: 944 },
    };
  });

  const app = await open("../../app/main.tsx", {
    width: 1200,
    height: 820,
    colorScheme: "light",
    platform: "macos",
    clock: { time: SCENARIO_NOW },
    host: fake.options,
  });
  await fake.pumpUntil(app, () => app.count("id:wb-meeting-toggle") === 1);
  return { app, fake, wrapUpCalls, templateCalls };
}

test("buildMeetingViewportContext maps selected elements, viewport, and active agents", () => {
  const ctx = buildMeetingViewportContext({
    noteId: "wb-1",
    title: "War Room",
    selectedIds: ["stk_1"],
    selectedLabels: ["Ship Phase 3"],
    viewport: { x: 10, y: 20, w: 1200, h: 760, zoom: 1.25 },
    peers: [{ id: "agent:claude", name: "Claude Code" }],
  });
  expect(ctx.noteId).toBe("wb-1");
  expect(ctx.selectedIds).toEqual(["stk_1"]);
  expect(ctx.selectedLabels).toEqual(["Ship Phase 3"]);
  expect(ctx.zoom).toBe(1.25);
  expect(ctx.activeAgents).toEqual(["Claude Code"]);
});

test("Whiteboard Meeting Mode toggles floating bar, tracks selection sync, and runs wrap-up", async () => {
  const { app, fake, wrapUpCalls } = await mountWhiteboardNote("zh");

  // Toggle Meeting Mode on -> floating meeting bar appears.
  expect(app.count("id:wb-meeting-bar")).toBe(0);
  await app.press("id:wb-meeting-toggle");
  await fake.pumpUntil(app, () => app.count("id:wb-meeting-bar") === 1);
  expect(app.count("id:wb-meeting-voice-status")).toBe(1);
  expect(app.texts().join(" ")).toContain("视口已同步");

  // Select a sticky element on the board -> selection awareness pill updates.
  await app.press("id:wb-node-stk_todo_1");
  await fake.pumpUntil(app, () => app.texts().join(" ").includes("已选中 1 个元素"));

  // Click Wrap up -> calls note.canvas.meetingWrapUp with createIssues: true.
  await app.press("id:wb-meeting-wrap-up");
  await fake.pumpUntil(app, () => wrapUpCalls.length === 1);
  expect(wrapUpCalls[0]).toEqual({ id: BOARD_ID, createIssues: true });

  // Exit Meeting Mode -> returns to toggle button.
  await app.press("id:wb-meeting-exit");
  await fake.pumpUntil(app, () => app.count("id:wb-meeting-toggle") === 1);
  expect(app.count("id:wb-meeting-bar")).toBe(0);
});

test("Whiteboard Template Picker supports apply and organize modes", async () => {
  const { app, fake, templateCalls } = await mountWhiteboardNote("zh");

  // Open template picker in Meeting Mode.
  await app.press("id:wb-meeting-toggle");
  await fake.pumpUntil(app, () => app.count("id:wb-meeting-templates-trigger") === 1);
  await app.press("id:wb-meeting-templates-trigger");
  await fake.pumpUntil(app, () => app.count("id:wb-meeting-templates-menu") === 1);

  expect(app.count("id:wb-tpl-card-architecture")).toBe(1);
  expect(app.count("id:wb-tpl-card-kickoff")).toBe(1);
  expect(app.count("id:wb-tpl-card-brainstorm")).toBe(1);
  expect(app.count("id:wb-tpl-card-retro")).toBe(1);

  // Trigger apply mode on kickoff template.
  await app.press("id:wb-tpl-apply-kickoff");
  await fake.pumpUntil(app, () => templateCalls.length === 1);
  expect(templateCalls[0]).toEqual({ id: BOARD_ID, template: "kickoff", mode: "apply" });

  // Re-open template picker and trigger organize mode on architecture template.
  await app.press("id:wb-meeting-templates-trigger");
  await fake.pumpUntil(app, () => app.count("id:wb-tpl-organize-architecture") === 1);
  await app.press("id:wb-tpl-organize-architecture");
  await fake.pumpUntil(app, () => templateCalls.length === 2);
  expect(templateCalls[1]).toEqual({ id: BOARD_ID, template: "architecture", mode: "organize" });
});

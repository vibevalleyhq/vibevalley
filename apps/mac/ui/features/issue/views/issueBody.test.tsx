import "../../../infra/polyfill";
import { expect, open, test } from "nsh/test";

import { setLocale } from "@vibevalley/i18n";
import "@vibevalley/i18n/catalogs";
import type { DocView, Issue, IssueId, Note, NoteId, Suggestion, SuggestionId } from "@vibevalley/protocol";

import { withBoardIssues } from "../../../fixtures/board";
import { fakeHost } from "../../../fixtures/fakeHost";
import { SCENARIO_NOW, scenarios } from "../../../fixtures/scenarios";
import { buildFamilyMermaidDag } from "./FamilyDetail";

function makeDocNote(id: string, title: string): Note {
  return {
    id: id as NoteId,
    title,
    noteType: "doc",
    seq: 1,
    version: 1,
    versions: [],
    by: "user",
    byName: "User",
    at: SCENARIO_NOW - 10_000,
    updated: SCENARIO_NOW - 1_000,
    sortOrder: 0,
  };
}

function makeDocView(noteId: string, title = "Issue Body"): DocView {
  return {
    noteId: noteId as NoteId,
    title,
    blocks: [
      { id: "b1", type: "heading", level: 2, text: "Design Goal" },
      { id: "b2", type: "prose", text: "Keep rich collaborative blocks synchronized with issue.description." },
    ],
    wordCount: 10,
    slideCount: 0,
    extractedLinks: [],
  };
}

test("TodoDetail renders embedded collaborative BlockDocView directly from issue.bodyNoteId without duplicate title input", async () => {
  setLocale("en");
  const baseTodo =
    scenarios.typical.state.board.issues.find((i) => i.status === "backlog") ?? scenarios.typical.state.board.issues.find((i) => i.status === "todo");
  if (!baseTodo) throw new Error("typical scenario must include a backlog or todo issue");
  const bodyNote = makeDocNote("note-body-1", baseTodo.title);
  const draftTodo: Issue = {
    ...baseTodo,
    status: "backlog",
    bodyNoteId: bodyNote.id,
    description: "## Existing Context\n\nLegacy markdown summary.",
    stage: { state: "draft", acts: [] },
  };
  const docView = makeDocView(bodyNote.id);
  const state = {
    ...scenarios.typical.state,
    board: withBoardIssues(
      scenarios.typical.state.board,
      scenarios.typical.state.board.issues.map((i) => (i.id === draftTodo.id ? draftTodo : i)),
    ),
  };
  const fake = fakeHost({ state, responses: scenarios.typical.responses }, { route: `/issues/${draftTodo.id}`, locale: "en" });
  fake.respond("note.get", () => bodyNote);
  fake.respond("note.doc.view", () => docView);
  fake.respond("note.link.list", () => ({ outgoing: [], backlinks: [] }));
  fake.respond("entity.link.list", () => ({ outgoing: [], backlinks: [] }));
  fake.respond("note.suggestion.list", () => []);

  const app = await open("../../../app/main.tsx", {
    width: 1200,
    height: 850,
    colorScheme: "light",
    platform: "macos",
    clock: { time: SCENARIO_NOW },
    host: fake.options,
  });
  await fake.pumpUntil(app, () => app.count("id:note-block-doc-view") === 1 && app.count("id:doc-blocks-list") === 1);

  expect(app.count("id:doc-title-input")).toBe(0);
  expect(app.count("id:issue-open-body-note")).toBe(0);

  await app.press("id:issue-more-menu");
  await fake.pumpUntil(app, () => app.count("id:issue-open-body-note") === 1);
});

test("IssueDetail renders pending agent note_suggestion on materialized body and accepts it", async () => {
  setLocale("en");
  const baseActive = scenarios.typical.state.board.issues.find((i) => i.status === "in_progress" || i.status === "in_review");
  if (!baseActive) throw new Error("typical scenario must include an active issue");
  const bodyNote = makeDocNote("note-body-2", baseActive.title);
  const activeIssue: Issue = {
    ...baseActive,
    bodyNoteId: bodyNote.id,
  };
  const docView = makeDocView(bodyNote.id);
  let suggestions: Suggestion[] = [
    {
      id: "sug-agent-1" as SuggestionId,
      noteId: bodyNote.id,
      path: "structure/doc.json",
      author: "agent:arch",
      baseRev: 1,
      change: { content: "{}", summary: "Add rollout verification checklist" },
      status: "open",
      createdAt: SCENARIO_NOW - 500,
    },
  ];
  const state = {
    ...scenarios.typical.state,
    board: withBoardIssues(
      scenarios.typical.state.board,
      scenarios.typical.state.board.issues.map((i) => (i.id === activeIssue.id ? activeIssue : i)),
    ),
  };
  const fake = fakeHost({ state, responses: scenarios.typical.responses }, { route: `/issues/${activeIssue.id}`, locale: "en" });
  fake.respond("note.get", () => bodyNote);
  fake.respond("note.doc.view", () => docView);
  fake.respond("note.link.list", () => ({ outgoing: [], backlinks: [] }));
  fake.respond("entity.link.list", () => ({ outgoing: [], backlinks: [] }));
  fake.respond("note.suggestion.list", () => suggestions);
  fake.respond("note.suggestion.accept", () => {
    const accepted: Suggestion = { ...suggestions[0], status: "accepted", resolvedAt: SCENARIO_NOW };
    suggestions = [accepted];
    return accepted;
  });

  const app = await open("../../../app/main.tsx", {
    width: 1200,
    height: 900,
    colorScheme: "light",
    platform: "macos",
    clock: { time: SCENARIO_NOW },
    host: fake.options,
  });
  await fake.pumpUntil(app, () => app.count("id:issue-body-suggestion") === 1 && app.count("id:note-block-doc-view") === 1);
  expect(app.texts().join("\n")).toContain("Add rollout verification checklist");

  await app.press("id:issue-body-suggestion-accept");
  await fake.pumpUntil(app, () => fake.calls.some((c) => c.op === "note.suggestion.accept") && app.count("id:issue-body-suggestion") === 0);
});

test("FamilyDetail renders collaborative body editor without IssueNotes and with IssueActivity fallback composer", async () => {
  setLocale("en");
  const sample = scenarios.typical.state.board.issues.at(0);
  if (sample === undefined) throw new Error("typical scenario must include issues");
  const parentIssue: Issue = {
    ...sample,
    id: "i-family-1" as IssueId,
    number: 88,
    title: "Epic unified body parity",
    description: "Family scope overview",
    status: "in_progress",
    owner: { kind: "user", id: "user" },
    parent: undefined,
    stage: { state: "working", acts: [] },
  };
  const childIssue: Issue = {
    ...sample,
    id: "i-family-child" as IssueId,
    number: 89,
    title: "Child sub-issue",
    parent: parentIssue.id,
  };
  const state = {
    ...scenarios.typical.state,
    board: withBoardIssues(scenarios.typical.state.board, [parentIssue, childIssue]),
  };
  const fake = fakeHost({ state, responses: scenarios.typical.responses }, { route: `/issues/${parentIssue.id}`, locale: "en" });
  fake.respond("issue.comment.list", () => []);
  fake.respond("note.link.list", () => ({ outgoing: [], backlinks: [] }));
  fake.respond("entity.link.list", () => ({ outgoing: [], backlinks: [] }));

  const app = await open("../../../app/main.tsx", {
    width: 1200,
    height: 950,
    colorScheme: "light",
    platform: "macos",
    clock: { time: SCENARIO_NOW },
    host: fake.options,
  });
  await fake.pumpUntil(app, () => app.count("id:issue-family") === 1 && app.count("id:issue-requirement") === 1 && app.count("id:issue-activity") === 1);
  expect(app.count("id:issue-comment-composer")).toBe(1);
  expect(app.count("id:issue-notes")).toBe(0);
  expect(app.count("id:issue-attachments")).toBe(1);
  expect(app.count("id:family-children-panel")).toBe(1);
  expect(app.count("id:family-dag-section")).toBe(1);
  expect(app.count("id:family-quick-add-input")).toBe(1);
  expect(app.texts()).not.toContain("user");

  const blockedChild: Issue = {
    ...childIssue,
    id: "i-family-child-2" as IssueId,
    number: 90,
    title: "Blocked child",
    blockedBy: [childIssue.id],
  };
  const dag = buildFamilyMermaidDag(parentIssue, [childIssue, blockedChild], [parentIssue, childIssue, blockedChild]);
  expect(dag).toContain("flowchart LR");
  expect(dag).toContain("n_88 --> n_89");
  expect(dag).toContain("n_89 -.->|blocks| n_90");
});

test("issue body table spans its frame with centered headers, and bullet and task lists start their text on one edge", async () => {
  setLocale("zh");
  const baseTodo =
    scenarios.typical.state.board.issues.find((i) => i.status === "backlog") ?? scenarios.typical.state.board.issues.find((i) => i.status === "todo");
  if (!baseTodo) throw new Error("typical scenario must include a backlog or todo issue");
  const bodyNote = makeDocNote("note-body-table", baseTodo.title);
  const todo: Issue = { ...baseTodo, status: "backlog", bodyNoteId: bodyNote.id, stage: { state: "draft", acts: [] } };
  const docView: DocView = {
    ...makeDocView(bodyNote.id),
    blocks: [
      {
        id: "t1",
        type: "table",
        headers: ["**组件模块**", "`核心策略`", "预期收益"],
        rows: [["`oauth2::RefreshLock`", "`KeyLock<TenantId>` 并发合并", "消除双端同时刷新引发令牌作废"]],
      },
      { id: "l1", type: "bulleted", text: "紧邻列表项保持紧凑排版节奏" },
      { id: "c1", type: "todo", checked: false, text: "与控制台联调 429 横幅" },
    ],
  };
  const state = {
    ...scenarios.typical.state,
    board: withBoardIssues(
      scenarios.typical.state.board,
      scenarios.typical.state.board.issues.map((i) => (i.id === todo.id ? todo : i)),
    ),
  };
  const fake = fakeHost({ state, responses: scenarios.typical.responses }, { route: `/issues/${todo.id}`, locale: "zh" });
  fake.respond("note.get", () => bodyNote);
  fake.respond("note.doc.view", () => docView);
  fake.respond("note.link.list", () => ({ outgoing: [], backlinks: [] }));
  fake.respond("entity.link.list", () => ({ outgoing: [], backlinks: [] }));
  fake.respond("note.suggestion.list", () => []);

  const app = await open("../../../app/main.tsx", {
    width: 1440,
    height: 900,
    colorScheme: "light",
    platform: "macos",
    clock: { time: SCENARIO_NOW },
    host: fake.options,
  });
  await fake.pumpUntil(app, () => app.count("id:doc-table-t1") === 1 && app.count("id:doc-todo-c1") === 1);

  const table = app.layout("id:doc-table-t1")!;
  const headers = [0, 1, 2].map((i) => app.layout(`id:doc-table-t1 >> id:vv-doc-table-header-${i}`)!);
  const lastHeader = headers[2];
  // The last column reaches the frame's right edge (cell padding aside), so the header fill is not cut short.
  expect(table.x + table.width - (lastHeader.x + lastHeader.width)).toBeLessThanOrEqual(16);
  const centers = headers.map((h) => h.y + h.height / 2);
  expect(Math.abs(centers[1] - centers[0])).toBeLessThanOrEqual(1);
  expect(Math.abs(centers[2] - centers[0])).toBeLessThanOrEqual(1);

  const listText = app.layout("id:doc-block-input-l1")!;
  const todoText = app.layout("id:doc-block-input-c1")!;
  expect(Math.abs(listText.x - todoText.x)).toBeLessThanOrEqual(1);
});
